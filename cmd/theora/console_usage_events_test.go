package main_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func consoleChat(t *testing.T) *testConsole {
	t.Helper()
	home, profile := configuredHome(t)
	model := testdir.ModelServer(t, func(*http.Request, codex.Request) (codex.Response, error) {
		return codex.Response{Items: []codex.Item{{Kind: "message", Role: "assistant", Text: "Edition ready."}}, Usage: codex.Usage{Input: 93, CachedInput: 20, Output: 11}}, nil
	})
	return startConsole(t, home, profile, model)
}

// lastAnswer is the newest answer a conversation shows.
func lastAnswer(v conversation.View) string {
	for _, i := range slices.Backward(v.Items) {
		if i.Kind == "assistant" {
			return i.Text
		}
	}
	return ""
}

func consoleChatReply(c *testConsole, repo, title string) conversation.View {
	c.t.Helper()
	ctx, cancel := context.WithCancel(c.t.Context())
	defer cancel()
	events := c.events(ctx, "")
	path := c.createConversation(repo, title)
	var view conversation.View
	waitConsole(c.t, events, "edition reply", func() bool {
		view = c.view(path)
		return view.Status == "idle" && lastAnswer(view) == "Edition ready."
	})
	return view
}

// Behavior 76: the usage settings sum a project's calls in a period under each grouping, and keep Claude's cache
// writes apart from calls whose provider did not report them.
func TestSRTConsoleUsageScope(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	repo, other := projectRepo(t), projectRepo(t)
	home, profile := configuredHome(t)
	c := startConsole(t, home, profile, usageModelServer(t))
	c.call("POST", "/api/accounts", map[string]string{"provider": "anthropic", "key": "fixture-key"}, 200)
	earlier := usageReply(c, repo, "openai", "Earlier edition")
	if _, err := policyDB(t, home).Exec("UPDATE usage SET recorded_at=? WHERE conversation_id=?", time.Now().UTC().Add(-48*time.Hour).Format(time.RFC3339Nano), earlier); err != nil {
		t.Fatal(err)
	}
	since := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
	usageReply(c, other, "anthropic", "Another project")
	current := usageReply(c, repo, "anthropic", "Current edition")
	stored := c.view("/api/conversations/" + current).Project
	claude := store.UsageTotals{Input: 92, NewInput: 50, CachedInput: 30, CacheWrite: 12, Output: 7}
	codexUse := store.UsageTotals{Input: 93, NewInput: 73, CachedInput: 20, Output: 11, CacheWriteUnknown: 1}
	both, twice, once := usageFigures(claude, claude, codexUse), usageFigures(claude, claude), usageFigures(codexUse)
	today, before := time.Now().Format(time.DateOnly), time.Now().Add(-48*time.Hour).Format(time.DateOnly)
	project := url.Values{"project": {stored}}
	period := url.Values{"project": {stored}, "since": {since}}
	for _, check := range []struct {
		by    string
		query url.Values
		want  string
	}{
		{"provider", url.Values{}, both + " | anthropic " + twice + " | openai " + once},
		{"model", url.Values{}, both + " | chat anthropic " + twice + " | chat openai " + once},
		{"account", url.Values{}, both + " | anthropic " + twice + " | openai " + once},
		{"role", url.Values{}, both + " | assistant " + both},
		{"date", url.Values{}, both + " | " + today + " " + twice + " | " + before + " " + once},
		{"owner", project, usageFigures(claude, codexUse) + " | " + earlier + " conversation Earlier edition " + once + " | " + current + " conversation Current edition " + usageFigures(claude)},
		{"owner", period, usageFigures(claude) + " | " + current + " conversation Current edition " + usageFigures(claude)},
	} {
		if got := usageRead(c, check.by, check.query, stored); got != check.want {
			t.Fatalf("usage by %s %v:\n got %s\nwant %s", check.by, check.query, got, check.want)
		}
	}
	c.call("GET", "/api/usage", nil, 400)
	checkUsageInArchive(c, current, stored, period, usageFigures(claude))
}

// The same calls are priced at today's rates even while archived. A missing projection
// can be rebuilt without reopening the chat, and an unreadable pack affects only its own totals.
func checkUsageInArchive(c *testConsole, id, repo string, period url.Values, figures string) {
	t := c.t
	path := "/api/conversations/" + id
	cost := func(rate string, want float64) {
		c.call("PUT", "/api/settings/prices", wire{"provider": "anthropic", "model": "chat", "price": wire{"input": rate, "output": rate, "cached_input": rate, "cache_write": rate}}, 200)
		var report struct {
			Worth struct{ USD float64 }
			Rows  []struct{ Worth struct{ USD float64 } }
		}
		c.get("/api/usage?by=model&"+period.Encode(), &report)
		if report.Worth.USD != want || len(report.Rows) != 1 || report.Rows[0].Worth.USD != want {
			t.Fatalf("price %s: %+v", rate, report)
		}
	}
	cost("1", 0.000099)
	c.waitCleanup()
	c.call("POST", path+"/archive", nil, 200)
	cost("2", 0.000198)
	pack := oneArchivePath(t, c.home, "archive", "*", id+".tar.gz")
	if _, err := policyDB(t, c.home).Exec("DELETE FROM archived_usage WHERE item=?", id); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(pack, pack+".away"); err != nil {
		t.Fatal(err)
	}
	var partial struct {
		Total         store.UsageTotals
		ArchiveErrors map[string]string `json:"archive_errors"`
	}
	c.get("/api/usage?by=date", &partial)
	if partial.Total.Input != 185 || !strings.Contains(partial.ArchiveErrors[id], pack) {
		t.Fatalf("partial report: %+v", partial)
	}
	if err := os.Rename(pack+".away", pack); err != nil {
		t.Fatal(err)
	}
	check := func() {
		if got := usageRead(c, "owner", period, repo); got != figures+" | "+id+" conversation Current edition "+figures {
			t.Fatalf("after archiving: %s", got)
		}
	}
	check()
	if err := os.Rename(pack, pack+".away"); err != nil {
		t.Fatal(err)
	}
	check()
	if err := os.Rename(pack+".away", pack); err != nil {
		t.Fatal(err)
	}
	c.call("GET", path, nil, 200)
	check()
	c.call("POST", path+"/archive", nil, 200)
	c.call("POST", "/api/archives/delete", wire{"ids": []string{id}}, 200)
	var after store.UsageReport
	c.get("/api/usage?by=model&"+period.Encode(), &after)
	if after.Total.Calls != 0 || len(after.Rows) != 0 {
		t.Fatal(after)
	}
}

// usageModelServer answers Claude calls with cache reads and writes, and Responses calls without cache writes.
func usageModelServer(t *testing.T) string {
	return testdir.ProviderServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "GET":
			io.WriteString(w, `{"data":[{"id":"chat","context_window":100000}]}`)
		case r.URL.Path == "/v1/messages":
			w.Header().Set("Content-Type", "text/event-stream")
			event := func(name, data string) { fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, data) }
			event("content_block_start", `{"index":0,"content_block":{"type":"text","text":"Edition ready."}}`)
			event("content_block_stop", `{"index":0}`)
			event("message_delta", `{"delta":{"stop_reason":"end_turn"},"usage":{"input_tokens":50,"cache_read_input_tokens":30,"cache_creation_input_tokens":12,"output_tokens":7}}`)
			event("message_stop", "{}")
		default:
			testdir.WriteModelResponse(t, w, codex.Response{Items: []codex.Item{{Kind: "message", Role: "assistant", Text: "Edition ready."}}, Usage: codex.Usage{Input: 93, CachedInput: 20, Output: 11}})
		}
	})
}

func usageReply(c *testConsole, repo, provider, title string) string {
	c.t.Helper()
	ctx, cancel := context.WithCancel(c.t.Context())
	defer cancel()
	events := c.events(ctx, "")
	var created struct{ ID string }
	body := map[string]any{"project": repo, "text": title, "model": modelTarget(provider, "chat")}
	c.listChatModels(provider)
	if err := json.Unmarshal(c.call("POST", "/api/conversations", body, 200), &created); err != nil {
		c.t.Fatal(err)
	}
	c.waitReply(events, "/api/conversations/"+created.ID, "Edition ready.")
	return created.ID
}

// usageRead returns the report as "total | row | row", each row as its key or provider, kind, title and figures.
// Account rows show their provider, since account names come from the provider.
func usageRead(c *testConsole, by string, query url.Values, repo string) string {
	var report struct {
		Total store.UsageTotals
		Rows  []struct {
			Key, Provider, Kind, Title, Repo string
			Usage                            store.UsageTotals
		}
	}
	query = maps.Clone(query)
	query.Set("by", by)
	c.get("/api/usage?"+query.Encode(), &report)
	parts := []string{usageFigures(report.Total)}
	for _, r := range report.Rows {
		if by == "account" {
			r.Key = ""
		}
		if r.Kind != "" && r.Repo != repo {
			r.Title += " in " + r.Repo
		}
		parts = append(parts, strings.Join(slices.DeleteFunc([]string{r.Key, r.Provider, r.Kind, r.Title, usageFigures(r.Usage)}, func(s string) bool { return s == "" }), " "))
	}
	return strings.Join(parts, " | ")
}

func usageFigures(rows ...store.UsageTotals) string {
	var u store.UsageTotals
	for _, r := range rows {
		u.Input += r.Input
		u.NewInput += r.NewInput
		u.CachedInput += r.CachedInput
		u.CacheWrite += r.CacheWrite
		u.Output += r.Output
		u.CacheWriteUnknown += r.CacheWriteUnknown
	}
	return fmt.Sprintf("in=%d new=%d hit=%d write=%d out=%d unknown=%d", u.Input, u.NewInput, u.CachedInput, u.CacheWrite, u.Output, u.CacheWriteUnknown)
}

// Behavior 77: reconnecting resumes after the last received event, or requests a full refresh when the backlog exceeds the replay limit.
func TestSRTConsoleReplayCursor(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	repo := projectRepo(t)
	c := consoleChat(t)
	chat := consoleChatReply(c, repo, "Plan the next edition")
	path := "/api/conversations/" + chat.ID + "/todos"
	todo := func(title string) {
		c.call("PUT", path, map[string]any{"items": []store.Todo{{Body: title, Status: "todo"}}}, 200)
	}
	// Every connection first tells the states of all conversations and Tasks.
	next := func(s consoleEvents) consoleEvent {
		for {
			if e := s.next(t, "console event"); e.Kind != "attention" {
				return e
			}
		}
	}
	live, disconnect := context.WithCancel(t.Context())
	defer disconnect()
	stream := c.events(live, "")
	if e := next(stream); e.Kind != "ready" {
		t.Fatalf("stream opened with %+v", e)
	}
	todo("Select a title")
	last := nextEvent(t, stream, "todo", "")
	if last.ID == "" {
		t.Fatalf("no cursor for the delivered change: %+v", last)
	}
	disconnect()
	c.call("PUT", path, map[string]any{"items": []store.Todo{}}, 200)
	reconnected, disconnectAgain := context.WithCancel(t.Context())
	defer disconnectAgain()
	stream = c.events(reconnected, last.ID)
	replay := next(stream)
	var change store.Event
	if replay.Kind != "todo" || replay.ID == last.ID || json.Unmarshal([]byte(replay.Data), &change) != nil || change.Conversation != chat.ID || !strings.Contains(change.Summary, "0") {
		t.Fatalf("unexpected replay after %s: %+v", last.ID, replay)
	}
	if e := next(stream); e.Kind != "ready" {
		t.Fatalf("unexpected replayed event: %+v", e)
	}
	disconnectAgain()
	for i := range 501 {
		todo(fmt.Sprintf("Review section %d", i+1))
	}
	reset := next(c.events(t.Context(), replay.ID))
	if reset.Kind != "reset" {
		t.Fatalf("expected a full refresh, received %+v", reset)
	}
}
