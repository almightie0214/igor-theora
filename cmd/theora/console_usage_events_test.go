package main_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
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

func consoleChatReply(c *testConsole, repo, title string) conversation.View {
	c.t.Helper()
	ctx, cancel := context.WithCancel(c.t.Context())
	defer cancel()
	events := c.events(ctx, "")
	path := c.createConversation(repo, title)
	var view conversation.View
	waitConsole(c.t, events, "edition reply", func() bool {
		view = c.view(path)
		return view.Status == "idle" && len(view.Items) > 0 && view.Items[len(view.Items)-1].Text == "Edition ready."
	})
	return view
}

// Behavior 76: selecting a project and period reports where the tokens in that range were used.
func TestSRTConsoleUsageScope(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	repo, other := projectRepo(t), projectRepo(t)
	c := consoleChat(t)
	consoleChatReply(c, repo, "Earlier edition")
	since := time.Now().UTC().Format(time.RFC3339Nano)
	consoleChatReply(c, other, "Another project")
	selected := consoleChatReply(c, repo, "Current edition")
	query := url.Values{"project": {selected.Repo}, "since": {since}}
	var report struct {
		Total store.UsageTotals
		Rows  []struct {
			ID, Title string
			Details   []struct {
				Role, Model string
				Usage       store.UsageTotals
			}
		}
	}
	c.get("/api/usage?"+query.Encode(), &report)
	if len(report.Rows) != 1 || report.Rows[0].ID != selected.ID || report.Rows[0].Title != "Current edition" {
		t.Fatalf("unexpected usage rows: %+v", report.Rows)
	}
	if report.Total.NewInput != 73 || report.Total.CachedInput != 20 || report.Total.Output != 11 {
		t.Fatalf("filtered usage total: %+v", report.Total)
	}
	for _, d := range report.Rows[0].Details {
		if d.Role == "assistant" && d.Model == "chat" && d.Usage.NewInput == 73 && d.Usage.CachedInput == 20 && d.Usage.Output == 11 {
			return
		}
	}
	t.Fatalf("missing assistant model usage: %+v", report.Rows[0].Details)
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
	live, disconnect := context.WithCancel(t.Context())
	defer disconnect()
	stream := c.events(live, "")
	if e := receive(t, stream, nil, "console event"); e.Kind != "ready" {
		t.Fatalf("stream opened with %+v", e)
	}
	todo("Select a title")
	last := receive(t, stream, nil, "console event")
	if last.Kind != "todo" || last.ID == "" {
		t.Fatalf("no cursor for the delivered change: %+v", last)
	}
	disconnect()
	c.call("PUT", path, map[string]any{"items": []store.Todo{}}, 200)
	reconnected, disconnectAgain := context.WithCancel(t.Context())
	defer disconnectAgain()
	stream = c.events(reconnected, last.ID)
	replay := receive(t, stream, nil, "console event")
	var change store.Event
	if replay.Kind != "todo" || replay.ID == last.ID || json.Unmarshal([]byte(replay.Data), &change) != nil || change.Conversation != chat.ID || !strings.Contains(change.Summary, "0") {
		t.Fatalf("unexpected replay after %s: %+v", last.ID, replay)
	}
	if e := receive(t, stream, nil, "console event"); e.Kind != "ready" {
		t.Fatalf("unexpected replayed event: %+v", e)
	}
	disconnectAgain()
	for i := range 501 {
		todo(fmt.Sprintf("Review section %d", i+1))
	}
	reset := receive(t, c.events(t.Context(), replay.ID), nil, "console event")
	if reset.Kind != "reset" {
		t.Fatalf("expected a full refresh, received %+v", reset)
	}
}

func TestConsoleSavedRolesNotifyAfterReloadFailure(t *testing.T) {
	t.Parallel()
	home, profile := configuredHome(t)
	model := testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":[{"id":"chat","context_window":100000}]}`)
	})
	c := startConsole(t, home, profile, model)
	c.call("POST", "/api/models/refresh", map[string]string{"provider": "codex"}, 200)
	db := policyDB(t, home)
	if _, err := db.Exec("CREATE TRIGGER reject_role_apply BEFORE UPDATE OF configured_window ON provider_models BEGIN SELECT RAISE(ABORT,'cannot apply model window'); END"); err != nil {
		t.Fatal(err)
	}
	events := c.events(t.Context(), "")
	roles := allRoles(modelTarget("codex", "chat"))
	roles.Assistant = []config.Target{modelTarget("codex", "another-chat")}
	raw := c.call("PUT", "/api/settings/roles", map[string]any{"roles": roles}, 500)
	if !strings.Contains(string(raw), "cannot apply model window") {
		t.Fatalf("role reload error: %s", raw)
	}
	accountSettingsEvent(t, events)
	var saved struct{ Roles config.Roles }
	c.get("/api/settings/roles", &saved)
	if len(saved.Roles.Assistant) != 1 || saved.Roles.Assistant[0].Model != "another-chat" {
		t.Fatalf("persisted role: %+v", saved.Roles.Assistant)
	}
}
