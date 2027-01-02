package main_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// The lists that the companies answer with, as their documents show them. %s is where a new version comes in.
var modelLists = map[string]string{
	"api.openai.com/v1/models": `{"object":"list","data":[%s{"id":"gpt-6.3-astra","object":"model","created":1796000000,"owned_by":"openai"},
 {"id":"gpt-6.2-astra","object":"model","created":1793000000,"owned_by":"openai"},{"id":"gpt-6-astra-2026-09-01","object":"model","created":1799000000,"owned_by":"openai"},
 {"id":"gpt-6.2-sol","object":"model","created":1794000000,"owned_by":"openai"},{"id":"gpt-6-luna","object":"model","created":1790000000,"owned_by":"openai"}]}`,
	"api.anthropic.com/v1/models": `{"data":[%s{"type":"model","id":"claude-opus-5-5","line":"opus","created_at":"2026-08-01T00:00:00Z","max_input_tokens":1000000,"capabilities":{"effort":{"supported":true,"low":{"supported":true},"medium":{"supported":true},"high":{"supported":true}}}},
 {"type":"model","id":"claude-sonnet-5-1","created_at":"2026-12-01T00:00:00Z"},{"type":"model","id":"claude-sonnet-4-5-20250929","created_at":"2025-09-29T00:00:00Z","max_input_tokens":200000},{"type":"model","id":"claude-sonnet-4-20250514","created_at":"2025-05-22T00:00:00Z","max_input_tokens":200000},
 {"type":"model","id":"claude-haiku-5-5","line":"haiku","created_at":"2026-08-01T00:00:00Z","max_input_tokens":200000,"capabilities":{"effort":{"supported":false}}}]}`,
	"api.x.ai/v1/models": `{"object":"list","data":[%s{"id":"grok-4.7","aliases":["grok-4.7-latest"],"context_length":500000,"created":1790000000,"object":"model","owned_by":"xai","completion_text_token_price":80000,"capabilities":{"reasoning_effort":["low","medium","high","xhigh"],"default_reasoning_effort":"high"}},
 {"id":"grok-imagine-image","aliases":[],"context_length":1024,"created":1795000000,"object":"model","owned_by":"xai","image_price":200000000}]}`,
	"api.meta.ai/v1/models": `{"object":"list","data":[%s{"id":"muse-spark-1.3","object":"model","created":1790000000},{"id":"muse-ember-1.1","object":"model","created":1791000000},{"id":"muse-image-2","object":"model","created":1795000000}]}`,
}

// serveModelList answers a request for the models of a company, with the new versions of it once there are any.
func serveModelList(w http.ResponseWriter, r *http.Request, added ...string) bool {
	list, ok := modelLists[r.Host+r.URL.Path]
	if r.Method != "GET" || !ok {
		return false
	}
	fresh := ""
	for _, model := range added {
		fresh += model + ","
	}
	fmt.Fprintf(w, list, fresh)
	return true
}

const newerSol = `{"id":"gpt-6.4-sol","object":"model","created":1801000000,"owned_by":"openai"}`

// autoModels is what Theora settles by itself: the companies in their order, each with its main model, and the lists of the
// roles. One that Theora does not write has a star.
func (c *testConsole) autoModels() (companies string, roles map[string]string) {
	c.t.Helper()
	var auto struct {
		Companies []struct {
			Group string
			Main  *config.ModelName
		}
	}
	c.get("/api/settings/auto", &auto)
	for _, company := range auto.Companies {
		main := ""
		if company.Main != nil {
			main = company.Main.Model
		}
		companies += company.Group + ":" + main + " "
	}
	var settings struct {
		Roles map[string][]config.Target
		Auto  []string
	}
	c.get("/api/settings/roles", &settings)
	roles = map[string]string{}
	for role, targets := range settings.Roles {
		var names []string
		for _, t := range targets {
			names = append(names, strings.TrimSuffix(t.Model+" "+t.Effort, " "))
		}
		roles[role] = strings.Join(names, ", ")
		if !slices.Contains(settings.Auto, role) {
			roles[role] += "*"
		}
	}
	return strings.TrimSpace(companies), roles
}

// A person connects one service after another and chooses nothing. Theora writes the best model of each into the lists of the
// roles, in the order that the person settles later. A new version waits until the person takes it, and a list that they change
// is theirs.
func TestModelsChosenForAccounts(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	var newer atomic.Bool
	server := testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		added := []string{}
		if newer.Load() && r.Host == "api.openai.com" {
			added = append(added, newerSol)
		}
		if !serveModelList(w, r, added...) {
			t.Errorf("unexpected request: %s %s%s", r.Method, r.Host, r.URL.Path)
			http.NotFound(w, r)
		}
	})
	c := startConsole(t, home, profile, server)
	add := func(provider string) {
		t.Helper()
		c.call("POST", "/api/accounts", map[string]string{"provider": provider, "key": "fixture-" + provider}, 200)
		c.listChatModels()
	}
	check := func(companies string, roles map[string]string, first string) {
		t.Helper()
		gotCompanies, gotRoles := c.autoModels()
		var defaults struct{ Model config.Target }
		c.get("/api/conversations/defaults", &defaults)
		if gotFirst := strings.TrimSpace(defaults.Model.Model + " " + defaults.Model.Effort); gotCompanies != companies || !maps.Equal(gotRoles, roles) || gotFirst != first {
			t.Fatalf("companies %q, want %q\nroles %v, want %v\nfirst conversation %q, want %q", gotCompanies, companies, gotRoles, roles, gotFirst, first)
		}
	}
	all := func(mains, quicks, judges string) map[string]string {
		return map[string]string{"orchestrator": mains, "implementer": mains, "reviewer": mains, "reader": quicks, "judge": judges}
	}
	order := func(status int, companies ...string) {
		t.Helper()
		c.call("PUT", "/api/settings/auto", wire{"order": companies}, status)
	}
	choose := func(roles wire) { c.call("PUT", "/api/settings/roles", wire{"roles": roles}, 200) }

	add("openai")
	check("openai:gpt-6.3-astra", all("gpt-6.3-astra high", "gpt-6-luna high", "gpt-6-luna low"), "gpt-6.3-astra medium")
	for _, provider := range []string{"meta", "xai", "anthropic"} {
		add(provider)
	}
	check("openai:gpt-6.3-astra meta:muse-spark-1.3 xai:grok-4.7 anthropic:claude-opus-5-5", all("gpt-6.3-astra high, muse-spark-1.3 high, grok-4.7 high, claude-opus-5-5 high",
		"gpt-6-luna high, muse-ember-1.1 high, grok-4.7 high, claude-haiku-5-5", "gpt-6-luna low, muse-ember-1.1 low, grok-4.7 low, claude-haiku-5-5"), "gpt-6.3-astra medium")
	checkListedModels(t, c)

	order(400, "anthropic", "openai", "xai")
	order(400, "anthropic", "openai", "xai", "xai")
	order(200, "anthropic", "openai", "xai", "meta")
	mains := "claude-opus-5-5 high, gpt-6.3-astra high, grok-4.7 high, muse-spark-1.3 high"
	quicks, judges := "claude-haiku-5-5, gpt-6-luna high, grok-4.7 high, muse-ember-1.1 high", "claude-haiku-5-5, gpt-6-luna low, grok-4.7 low, muse-ember-1.1 low"
	check("anthropic:claude-opus-5-5 openai:gpt-6.3-astra xai:grok-4.7 meta:muse-spark-1.3", all(mains, quicks, judges), "claude-opus-5-5 medium")

	// v0.7.0 left the lists that nobody chose empty and picked models for them at each use, and let a person choose the family of
	// the main model of a company. This version writes them once, and v0.7.0 would still find what it wrote.
	c.stop()
	settings := filepath.Join(home, "config", "theora.json")
	earlier := wire{"assistant": []wire{}, "orchestrator": []wire{}, "implementer": []wire{}, "reviewer": []wire{}, "reader": []wire{}, "judge": []wire{}}
	testdir.WriteJSON(t, settings, wire{"roles": earlier, "auto": wire{"order": []string{"anthropic", "openai", "xai", "meta"}, "main": map[string]string{"openai": "gpt-sol"}}})
	c = startWithHeldSettings(t, home, profile, server, settings)
	mains = strings.Replace(mains, "gpt-6.3-astra", "gpt-6.2-sol", 1)
	check("anthropic:claude-opus-5-5 openai:gpt-6.2-sol xai:grok-4.7 meta:muse-spark-1.3", all(mains, quicks, judges), "claude-opus-5-5 medium")
	var kept struct{ Roles map[string][]config.Target }
	data, err := os.ReadFile(settings)
	if err == nil {
		err = json.Unmarshal(data, &kept)
	}
	if err != nil || fixtureJSON(kept.Roles) != fixtureJSON(earlier) {
		t.Fatalf("what v0.7.0 wrote: %v, %v", kept.Roles, err)
	}

	newer.Store(true)
	c.listChatModels()
	check("anthropic:claude-opus-5-5 openai:gpt-6.4-sol xai:grok-4.7 meta:muse-spark-1.3", all(mains, quicks, judges), "claude-opus-5-5 medium")
	// A list that the person wrote stays theirs, also once Theora would write the same.
	choose(wire{"reviewer": []config.Target{{Provider: "anthropic", Model: "claude-opus-5-5", Effort: "high"}, {Provider: "openai", Model: "gpt-6.4-sol", Effort: "high"},
		{Provider: "xai", Model: "grok-4.7", Effort: "high"}, {Provider: "meta", Model: "muse-spark-1.3", Effort: "high"}}})
	var offered struct{ Newer []any }
	c.get("/api/settings/roles", &offered)
	if got, want := fixtureJSON(offered.Newer), `[{"model":"gpt-6.2-sol","provider":"openai","roles":["orchestrator","implementer"],"to":"gpt-6.4-sol"}]`; got != want {
		t.Fatalf("new versions: %s, want %s", got, want)
	}
	c.call("POST", "/api/settings/roles/newer", config.ModelName{Provider: "openai", Model: "gpt-6.2-sol"}, 200)
	renewed := all(strings.Replace(mains, "6.2-sol", "6.4-sol", 1), quicks, judges)
	renewed["reviewer"] += "*"
	check("anthropic:claude-opus-5-5 openai:gpt-6.4-sol xai:grok-4.7 meta:muse-spark-1.3", renewed, "claude-opus-5-5 medium")

	// What the person chooses for a role stays theirs, also none at all. A company without an account leaves the other lists.
	choose(wire{"orchestrator": []wire{}, "reviewer": []config.Target{{Provider: "meta", Model: "muse-spark-1.3", Effort: "high"}}})
	c.call("DELETE", "/api/accounts/openai", nil, 200)
	c.call("DELETE", "/api/accounts/xai", nil, 200)
	c.stop()
	c = startConsole(t, home, profile, server)
	own := all("claude-opus-5-5 high, muse-spark-1.3 high", "claude-haiku-5-5, muse-ember-1.1 high", "claude-haiku-5-5, muse-ember-1.1 low")
	own["orchestrator"], own["reviewer"] = "*", "muse-spark-1.3 high*"
	check("anthropic:claude-opus-5-5 meta:muse-spark-1.3", own, "")
	choose(wire{"orchestrator": nil}) // leaves it to Theora again
	own["orchestrator"] = own["implementer"]
	check("anthropic:claude-opus-5-5 meta:muse-spark-1.3", own, "claude-opus-5-5 medium")
	// One that comes back has its place, and its models once its list was read.
	c.call("POST", "/api/accounts", map[string]string{"provider": "openai", "key": "again"}, 200)
	check("anthropic:claude-opus-5-5 openai: meta:muse-spark-1.3", own, "claude-opus-5-5 medium")

	file := string(c.call("GET", "/api/settings/moved", nil, 200))
	for role, list := range own {
		own[role] = strings.TrimSuffix(list, "*") + "*"
	}
	checkMovedModels(t, profile, server, file, own)
}

// startWithHeldSettings starts the console on the settings of v0.7.0 while another program holds their file. The person reads why
// the models were not taken over, and the next look at the settings takes them over once the file is free.
func startWithHeldSettings(t *testing.T, home, profile, server, settings string) *testConsole {
	t.Helper()
	if runtime.GOOS != "windows" { // Elsewhere an open file can be replaced.
		return startConsole(t, home, profile, server)
	}
	held, err := os.Open(settings) // without FILE_SHARE_DELETE
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	c := startConsole(t, home, profile, server)
	unread := func() string { return string(c.call("GET", "/api/problems", nil, 200)) }
	if got := unread(); !strings.Contains(got, `"name":"theora.json"`) || !strings.Contains(got, "이 버전의 설정으로 옮기지 못했습니다") {
		t.Fatalf("settings that could not be taken over: %s", got)
	}
	if err := held.Close(); err != nil {
		t.Fatal(err)
	}
	if got := unread(); strings.Contains(got, "theora.json") {
		t.Fatalf("settings once their file is free: %s", got)
	}
	return c
}

// checkMovedModels has another computer with the same accounts take the models from files, and give them back.
func checkMovedModels(t *testing.T, profile, server, file string, own map[string]string) {
	t.Helper()
	there, _ := testdir.Home(t)
	c := startConsole(t, there, profile, server)
	c.waitCleanup()
	bring := func(text string, want map[string]string) (companies string) {
		t.Helper()
		before, was := c.autoModels()
		var brought struct{ Import string }
		if err := json.Unmarshal(c.call("POST", "/api/settings/moved", wire{"text": text, "take": []string{"roles"}}, 200), &brought); err != nil {
			t.Fatal(err)
		}
		companies, now := c.autoModels()
		if !maps.Equal(now, want) {
			t.Fatalf("models of another computer: %v, want %v", now, want)
		}
		c.call("POST", "/api/settings/moved/return", wire{"import": brought.Import}, 200)
		if after, now := c.autoModels(); after != before || !maps.Equal(now, was) {
			t.Fatalf("after taking them back: %s %v, want %s %v", after, now, before, was)
		}
		return companies
	}
	if got := bring(file, own); got != "anthropic: openai: meta:" {
		t.Fatalf("companies of another computer: %s", got)
	}
	// v0.7.0 had the models that take a conversation over apart.
	bring(`{"theora_settings":1,"unused_models":[],"roles":{"assistant":[{"provider":"meta","model":"muse-spark-1.3","effort":"low"}],"orchestrator":[],"implementer":null,"reviewer":[{"provider":"meta","model":"muse-spark-1.3","effort":"high"}],"reader":[],"judge":[]}}`,
		map[string]string{"orchestrator": "muse-spark-1.3 low*", "implementer": "*", "reviewer": "muse-spark-1.3 high*", "reader": "*", "judge": "*"})
}

// checkListedModels looks at what the lists leave to know: the sizes that only the documents tell, the efforts, and which
// versions are the latest. The picture model of xAI answers no conversation. A new version without a size leaves the one
// before it, for no conversation can have it yet.
func checkListedModels(t *testing.T, c *testConsole) {
	t.Helper()
	var choices struct {
		Models []struct {
			Model   string
			Window  int `json:"context_window"`
			Used    bool
			Older   bool
			Efforts []string
		}
	}
	c.get(usedModelsPath, &choices)
	var got []string
	for _, m := range choices.Models {
		line := fmt.Sprintf("%s %d", m.Model, m.Window)
		if m.Used == m.Older {
			t.Errorf("%s: used %t, older %t", m.Model, m.Used, m.Older)
		}
		if m.Older {
			line = "-" + line
		}
		if m.Model == "grok-4.7" {
			line += " " + strings.Join(m.Efforts, ",")
		}
		got = append(got, line)
	}
	want := []string{"claude-haiku-5-5 200000", "claude-opus-5-5 1000000", "-claude-sonnet-4-20250514 200000", "claude-sonnet-4-5-20250929 200000", "claude-sonnet-5-1 0",
		"muse-ember-1.1 1048576", "muse-image-2 0", "muse-spark-1.3 1048576",
		"-gpt-6-astra-2026-09-01 922000", "gpt-6-luna 922000", "-gpt-6.2-astra 922000", "gpt-6.2-sol 922000", "gpt-6.3-astra 922000",
		"grok-4.7 500000 low,medium,high,xhigh", "-grok-4.7-latest 500000"}
	if !slices.Equal(got, want) {
		t.Fatalf("models:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

const newerOpus = `{"type":"model","id":"claude-opus-5-6","line":"opus","created_at":"2026-12-20T00:00:00Z","max_input_tokens":1000000,"capabilities":{"effort":{"supported":true,"low":{"supported":true},"medium":{"supported":true},"high":{"supported":true}}}}`

// A new version is offered beside the one before it, and takes its place once the person says so. What has the earlier one goes
// on with it, and a person who wants it turns it on.
func TestEarlierVersions(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	testdir.WriteJSON(t, filepath.Join(profile, ".theora", "secrets", "anthropic-auth.json"), map[string]string{"provider": "anthropic", "api_key": "fixture"})
	var newer atomic.Bool
	server := testdir.ProviderServer(t, func(w http.ResponseWriter, r *http.Request) {
		added := []string{}
		if newer.Load() {
			added = append(added, newerOpus)
		}
		if serveModelList(w, r, added...) {
			return
		}
		raw, err := io.ReadAll(r.Body)
		var q struct{ Model string }
		if err != nil || json.Unmarshal(raw, &q) != nil {
			t.Errorf("request: %s, %v", raw, err)
		}
		answer := codex.Item{Text: "From " + q.Model}
		if strings.Contains(string(raw), "Start another") && !strings.Contains(string(raw), "tool_result") {
			answer = testdir.Call("conversation_start", "text", "Another", "project", "")
		}
		writeMessages(w, answer)
	})
	c := startConsole(t, home, profile, server)
	events := c.events(t.Context(), "")
	repo := projectRepo(t)
	was := config.Target{Provider: "anthropic", Model: "claude-opus-5-5", Effort: "low"}
	path := c.createWithModel(repo, "Hello", "full", was)
	c.waitReply(events, path, "From claude-opus-5-5")
	schedule := wire{"repo": repo, "body": "Tidy up", "model": was, "every": wire{"unit": "day", "clock": "09:00"}}
	var saved struct{ ID int64 }
	if err := json.Unmarshal(c.call("POST", "/api/schedules", schedule, 200), &saved); err != nil {
		t.Fatal(err)
	}
	check := func(on, first string) {
		t.Helper()
		var choices usedChoices
		c.get(usedModelsPath, &choices)
		var opus []string
		for _, m := range choices.Models {
			if m.Used && strings.Contains(m.Model, "opus") {
				opus = append(opus, m.Model)
			}
		}
		var defaults struct{ Model config.Target }
		c.get("/api/conversations/defaults", &defaults)
		if got := strings.TrimSpace(defaults.Model.Model + " " + defaults.Model.Effort); strings.Join(opus, " ") != on || got != first {
			t.Fatalf("offered %v, want %q; a new conversation begins with %q, want %q", opus, on, got, first)
		}
	}
	turn := func(model string, on bool, status int) {
		c.call("PUT", usedModelsPath, map[string]any{"models": []config.ModelName{{Provider: "anthropic", Model: model}}, "used": on}, status)
	}
	check("claude-opus-5-5", "claude-opus-5-5 low")
	newer.Store(true)
	c.listChatModels()
	check("claude-opus-5-5 claude-opus-5-6", "claude-opus-5-5 low")
	c.call("POST", "/api/settings/roles/newer", config.ModelName{Provider: "anthropic", Model: "claude-opus-5-5"}, 200)
	check("claude-opus-5-6", "claude-opus-5-6 low")

	was.Effort = "high"
	c.call("PUT", path+"/model", was, 200)
	c.sendMessage(path, "Start another")
	c.waitReply(events, path, "From claude-opus-5-5")
	var rows []conversation.ListEntry
	c.get("/api/conversations", &rows)
	started := slices.IndexFunc(rows, func(row conversation.ListEntry) bool { return row.Model.Model == "claude-opus-5-6" })
	if started < 0 {
		t.Fatalf("the conversation that the model started: %+v", rows)
	}
	c.call("POST", path+"/side", wire{"text": "Aside", "model": was}, 200)
	schedule["every"] = wire{"unit": "day", "clock": "10:00"}
	c.call("PUT", fmt.Sprintf("/api/schedules/%d", saved.ID), schedule, 200)

	turn("claude-opus-5-5", true, 200)
	c.call("PUT", "/api/conversations/"+rows[started].ID+"/model", was, 200)
	c.stop()
	c = startConsole(t, home, profile, server)
	check("claude-opus-5-5 claude-opus-5-6", "claude-opus-5-5 high")
	// One that the person turned off is for nothing any more. That takes that no role has it.
	turn("claude-opus-5-6", false, 400)
	quick := []config.Target{{Provider: "anthropic", Model: "claude-haiku-5-5"}}
	c.call("PUT", "/api/settings/roles", wire{"roles": wire{"orchestrator": quick, "implementer": quick, "reviewer": quick}}, 200)
	turn("claude-opus-5-5", false, 200)
	turn("claude-opus-5-6", false, 200)
	c.call("PUT", path+"/model", config.Target{Provider: "anthropic", Model: "claude-opus-5-6", Effort: "low"}, 400)
	check("", "claude-haiku-5-5")
	turn("claude-opus-5-5", true, 200)
	if companies, _ := c.autoModels(); companies != "anthropic:claude-opus-5-5" {
		t.Fatalf("the earlier version that the person wants: %s", companies)
	}
}

// writeMessages answers as the Messages format does, with words or one tool call.
func writeMessages(w http.ResponseWriter, item codex.Item) {
	event := func(name string, data any) {
		raw, _ := json.Marshal(data)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, raw)
	}
	w.Header().Set("Content-Type", "text/event-stream")
	block, stop := wire{"type": "text", "text": item.Text}, "end_turn"
	if item.Kind == "function_call" {
		block, stop = wire{"type": "tool_use", "id": item.CallID, "name": item.Name, "input": wire{}}, "tool_use"
	}
	event("content_block_start", wire{"index": 0, "content_block": block})
	if item.Kind == "function_call" {
		event("content_block_delta", wire{"index": 0, "delta": wire{"type": "input_json_delta", "partial_json": item.Arguments}})
	}
	event("content_block_stop", wire{"index": 0})
	event("message_delta", wire{"delta": wire{"stop_reason": stop}})
	event("message_stop", wire{})
}

// A conversation with the main model of a company has the quick one that Theora wrote for the small work, leaves a web search to
// the next of the list where the first cannot search, and goes on with the next of those that lead when the limits are used up,
// and with no other.
func TestConversationGoesOnWithNextCompany(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	// v0.7.0 left the lists of a person who never chose anything empty like this.
	testdir.WriteJSON(t, filepath.Join(home, "config", "theora.json"), wire{"roles": wire{"assistant": []wire{}, "orchestrator": []wire{}}})
	testdir.WriteJSON(t, filepath.Join(profile, ".theora", "secrets", "anthropic-auth.json"), map[string]string{"provider": "anthropic", "api_key": "first"})
	search := testdir.Call("web_search", "query", "print run", "question", "How many?")
	hit := codex.Item{Kind: "web_search_call", Raw: json.RawMessage(`{"type":"web_search_call","status":"completed","action":{"type":"search","sources":[{"url":"https://example.org/"}]}}`)}
	found := chatQuote("240", "https://example.org/")
	found.Items = append([]codex.Item{hit}, found.Items...)
	var full, gone atomic.Bool
	anthropic := func(w http.ResponseWriter, model, said string) {
		switch {
		case strings.Contains(said, `\"person\"`): // the name of the conversation
			if model != "claude-haiku-5-5" && !gone.Load() {
				t.Errorf("%s named the conversation", model)
			}
			writeMessages(w, codex.Item{Text: "Print run"})
		case gone.Load() && model == "claude-haiku-5-5":
			http.Error(w, `{"error":{"message":"this model is not supported"}}`, http.StatusBadRequest)
		case gone.Load():
			writeMessages(w, codex.Item{Text: "From the same company"})
		case full.Load():
			http.Error(w, `{"error":{"code":"insufficient_quota","details":{"error_code":"insufficient_quota"}}}`, http.StatusTooManyRequests)
		case strings.Contains(said, "tool_result") && strings.Contains(said, "240"):
			writeMessages(w, codex.Item{Text: "240 copies"})
		case strings.Contains(said, "tool_result"):
			writeMessages(w, codex.Item{Text: "Nothing was found"})
		default:
			writeMessages(w, search)
		}
	}
	c := startConsole(t, home, profile, testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		if serveModelList(w, r) {
			return
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		var q struct{ Model string }
		if err := json.Unmarshal(raw, &q); err != nil {
			t.Error(err)
		}
		if r.Host == "api.anthropic.com" {
			anthropic(w, q.Model, string(raw))
			return
		}
		answer := testdir.Text("OK") // the efforts being measured
		if q.Model == "gpt-6-luna" && bytes.Contains(raw, []byte(`"type":"web_search"`)) {
			answer = found
		} else if q.Model == "gpt-6.3-astra" {
			answer = testdir.Text("From the next company")
		}
		testdir.WriteModelResponse(t, w, answer)
	}))
	c.call("POST", "/api/accounts", map[string]string{"provider": "openai", "key": "second"}, 200)
	events := c.events(t.Context(), "")
	repo := projectRepo(t)
	path := c.createWithModel(repo, "How many were printed?", "full", config.Target{Provider: "anthropic", Model: "claude-opus-5-5", Effort: "low"})
	c.waitReply(events, path, "240 copies")
	if companies, _ := c.autoModels(); companies != "anthropic:claude-opus-5-5 openai:gpt-6.3-astra" {
		t.Fatalf("a company beside the one that was there: %s", companies)
	}
	waitConsole(t, events, "name of the conversation", func() bool { return c.view(path).Title == "Print run" })

	full.Store(true)
	c.sendMessage(path, "And this year?")
	c.waitReply(events, path, "From the next company")
	lead := func(targets any) {
		c.call("PUT", "/api/settings/roles", wire{"roles": wire{"orchestrator": targets}}, 200)
	}
	for name, targets := range map[string][]config.Target{"none": {}, "own company": {{Provider: "anthropic", Model: "claude-haiku-5-5"}}} {
		lead(targets)
		kept := c.createListedConversation(repo, "And next year?", "full", config.Target{Provider: "anthropic", Model: "claude-opus-5-5", Effort: "low"})
		waitConsole(t, events, "used up limits with "+name, func() bool {
			var view struct{ Status string }
			c.get(kept, &view)
			return view.Status == "error"
		})
	}
	lead(nil)

	// The list tells who is next, of whichever company that is.
	full.Store(false)
	gone.Store(true)
	for _, next := range []struct {
		order []string
		says  string
	}{{[]string{"anthropic", "openai"}, "From the same company"}, {[]string{"openai", "anthropic"}, "From the next company"}} {
		c.call("PUT", "/api/settings/auto", wire{"order": next.order}, 200)
		path = c.createListedConversation(repo, "Hello", "full", config.Target{Provider: "anthropic", Model: "claude-haiku-5-5"})
		c.waitReply(events, path, next.says)
	}
}
