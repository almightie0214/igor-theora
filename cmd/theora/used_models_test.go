package main_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

const usedModelsPath = "/api/models/used"

type usedChoices struct {
	Models []struct {
		Provider, Model string
		Efforts         []string
		Used            bool
		Roles           []string
	}
	Problems map[string]string
}

func (c *testConsole) waitUsedModels(events consoleEvents, description string, ready func(usedChoices) bool) {
	c.t.Helper()
	for {
		if events.next(c.t, description).Kind == "settings" {
			var choices usedChoices
			c.get(usedModelsPath, &choices)
			if ready(choices) {
				return
			}
		}
	}
}

func checkInterruptedLookup(t *testing.T) {
	const heldPath = "/@openai/codex/latest"
	t.Helper()
	home, profile := testdir.Home(t)
	target := modelTarget("codex", "chat")
	writeSettings(t, home, config.Roles{Reviewer: []config.Target{target}})
	testdir.WriteJSON(t, filepath.Join(profile, ".theora", "secrets", "codex-auth.json"), accountOAuth("codex"))
	seed := codexServer(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"models":[{"slug":"chat","context_window":100000,"supported_reasoning_levels":[{"effort":"low"}]}]}`)
	})
	if out, err := childCLI(t, home, profile, seed, "models", "codex").CombinedOutput(); err != nil {
		t.Fatalf("seed catalog: %v: %s", err, out)
	}
	started, release := make(chan struct{}, 1), make(chan struct{})
	finish := sync.OnceFunc(func() { close(release) })
	defer finish()
	var requests atomic.Int32
	reply := testdir.ModelHandler(t, testdir.Fixed(testdir.Text("Still here")))
	handle := codexHandler(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/backend-api/codex/models" {
			io.WriteString(w, `{"models":[{"slug":"chat","context_window":100000,"supported_reasoning_levels":[{"effort":"low"}]}]}`)
			return
		}
		reply(w, r)
	})
	server := testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == heldPath && requests.Add(1) == 1 {
			started <- struct{}{}
			select {
			case <-release:
			case <-r.Context().Done():
				t.Errorf("interrupt canceled the shared request to %s", heldPath)
				return
			}
		}
		handle(w, r)
	})
	repo := projectRepo(t)
	c := startConsole(t, home, profile, server)
	events := c.events(t.Context(), "")
	first := c.createListedConversation(repo, "Stop this turn", "", modelTarget("codex", "chat"))
	receive(t, started, consoleEvents{activity: c.activity}, heldPath)
	second := c.createListedConversation(repo, "Keep this turn", "", modelTarget("codex", "chat"))
	// The console reports the start of a model request, not entry into the shared wait.
	waitConsole(t, events, "second conversation working", func() bool { return c.view(second).Status == "working" })
	c.call("POST", first+"/interrupt", nil, 200)
	waitConsole(t, events, "first conversation stopped", func() bool { return c.view(first).Status == "idle" })
	if status := c.view(second).Status; status != "working" {
		t.Fatalf("second conversation before release: %s", status)
	}
	finish()
	c.waitReply(events, second, "Still here")
	if n := requests.Load(); n != 1 {
		t.Fatalf("%s received %d requests", heldPath, n)
	}
}

func TestUsedModelsRegistryFailure(t *testing.T) {
	t.Parallel()
	t.Run("interrupt registry initiator", func(t *testing.T) {
		t.Parallel()
		checkInterruptedLookup(t)
	})
	home, profile := testdir.Home(t)
	writeSettings(t, home, allRoles(modelTarget("codex", "chat")))
	dir := filepath.Join(profile, ".theora", "secrets")
	for _, suffix := range []string{"", "-2"} {
		testdir.WriteJSON(t, filepath.Join(dir, "codex-auth"+suffix+".json"), accountOAuth("codex"))
	}
	legacy := accountOAuth("claude")
	legacy["user_agent"] = "obsolete"
	legacy["expires_at"] = time.Now().Add(-time.Hour).Format(time.RFC3339)
	testdir.WriteJSON(t, filepath.Join(dir, "claude-auth.json"), legacy)
	var queries atomic.Int32
	var online atomic.Bool
	reply := testdir.ModelHandler(t, testdir.Fixed(testdir.Text("Recovered")))
	server := testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Host + r.URL.Path {
		case "registry.npmjs.org/@openai/codex/latest":
			queries.Add(1)
			if online.Load() {
				io.WriteString(w, `{"version":"1.8.42"}`)
				return
			}
			http.Error(w, "offline", 503)
		case "chatgpt.com/backend-api/codex/models":
			io.WriteString(w, `{"models":[{"slug":"chat","context_window":100000,"supported_reasoning_levels":[{"effort":"low"}]}]}`)
		case "chatgpt.com/backend-api/codex/responses":
			reply(w, r)
		case "api.github.com/repos/anthropics/claude-code/releases/latest":
			io.WriteString(w, `{"tag_name":"v2.0.1"}`)
		case "platform.claude.com/v1/oauth/token", "api.anthropic.com/v1/models":
			if r.UserAgent() != "claude-cli/2.0.1 (external, cli)" {
				t.Errorf("%s: unexpected agent %s", r.URL.Path, r.UserAgent())
			}
			if r.Method == "POST" {
				io.WriteString(w, `{"access_token":"renewed","expires_in":3600}`)
				return
			}
			io.WriteString(w, `{"data":[{"id":"chat"}]}`)
		default:
			t.Errorf("unexpected request %s", r.URL)
			http.NotFound(w, r)
		}
	})
	repo := projectRepo(t)
	c := startConsole(t, home, profile, server)
	var choices usedChoices
	raw := c.call("POST", usedModelsPath+"/refresh", nil, 200)
	if err := json.Unmarshal(raw, &choices); err != nil {
		t.Fatal(err)
	}
	reason := choices.Problems["codex"]
	if queries.Load() != 1 || len(choices.Problems) != 1 || !strings.Contains(reason, "https://registry.npmjs.org/@openai/codex/latest") ||
		!strings.Contains(reason, "503") || len(choices.Models) != 1 || choices.Models[0].Provider != "claude" {
		t.Fatalf("registry requests %d, catalog %s", queries.Load(), raw)
	}
	checkRegistryRecovery(t, c, repo, &online, &queries)
}

func checkRegistryRecovery(t *testing.T, c *testConsole, repo string, online *atomic.Bool, queries *atomic.Int32) {
	t.Helper()
	events := c.events(t.Context(), "")
	c.call("POST", "/api/conversations", map[string]any{"repo": repo, "text": "Try while offline", "model": modelTarget("codex", "chat")}, 400)
	online.Store(true)
	c.call("GET", usedModelsPath, nil, 200)
	c.waitUsedModels(events, "automatic registry recovery", func(choices usedChoices) bool {
		return len(choices.Problems) == 0 && len(choices.Models) == 2
	})
	path := c.createListedConversation(repo, "Try again", "", modelTarget("codex", "chat"))
	c.waitReply(events, path, "Recovered")
	if queries.Load() != 2 {
		t.Fatalf("registry requests after recovery: %d", queries.Load())
	}
}

func TestUsedModelsDiscoverCatalog(t *testing.T) {
	t.Parallel()
	t.Run("conversation before model picker", checkDiscoveryAfterChat)
	home, profile := testdir.Home(t)
	writeSettings(t, home, allRoles(modelTarget("codex", "chat")))
	login := func(token string) {
		auth := accountOAuth("codex")
		auth["access_token"] = token
		testdir.WriteJSON(t, filepath.Join(profile, ".theora", "secrets", "codex-auth.json"), auth)
	}
	login("first")
	var queries atomic.Int32
	var offline atomic.Bool
	server := codexServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/backend-api/codex/models" {
			http.NotFound(w, r)
			return
		}
		attempt := queries.Add(1)
		if offline.Load() {
			http.Error(w, fmt.Sprintf("catalog offline (%d)", attempt), 503)
			return
		}
		io.WriteString(w, `{"models":[{"slug":"chat","supported_reasoning_levels":[{"effort":"low"}]}]}`)
	})
	c := startConsole(t, home, profile, server)
	events := c.events(t.Context(), "")
	discovered := func(choices usedChoices) bool {
		return len(choices.Models) == 1 && choices.Models[0].Provider == "codex" && choices.Models[0].Model == "chat" &&
			slices.Equal(choices.Models[0].Efforts, []string{"low"}) && len(choices.Problems) == 0
	}
	c.call("GET", usedModelsPath, nil, 200)
	c.waitUsedModels(events, "discovered codex catalog", discovered)
	c.call("DELETE", "/api/accounts/codex", nil, 200)
	c.waitUsedModels(events, "logout", func(choices usedChoices) bool { return len(choices.Models) == 0 && len(choices.Problems) == 0 })
	login("first")
	offline.Store(true)
	waitFailure := func(attempt int32) {
		t.Helper()
		reason := fmt.Sprintf("catalog offline (%d)", attempt)
		c.call("GET", usedModelsPath, nil, 200)
		c.waitUsedModels(events, reason, func(choices usedChoices) bool { return strings.Contains(choices.Problems["codex"], reason) })
		for range 3 {
			var choices usedChoices
			c.get(usedModelsPath, &choices)
			if !strings.Contains(choices.Problems["codex"], reason) || queries.Load() != attempt {
				t.Fatalf("catalog read retried or lost failure: %d requests, %+v", queries.Load(), choices)
			}
		}
	}
	waitFailure(2)
	login("replacement")
	waitFailure(3)
	c.stop()
	c = startConsole(t, home, profile, server)
	events = c.events(t.Context(), "")
	waitFailure(4)
	offline.Store(false)
	c.call("POST", "/api/models/refresh", map[string]string{"provider": "codex"}, 200)
	c.waitUsedModels(events, "recovered codex catalog", discovered)
}

func checkDiscoveryAfterChat(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	chat := []config.Target{{Provider: "codex", Model: "chat", Effort: "low"}}
	roles := config.Roles{Orchestrator: chat, Implementer: chat, Reviewer: chat}
	writeSettings(t, home, roles)
	testdir.WriteJSON(t, filepath.Join(profile, ".theora", "secrets", "codex-auth.json"), accountOAuth("codex"))
	var queries atomic.Int32
	reply := testdir.ModelHandler(t, testdir.Steps(
		testdir.Fixed(testdir.Text("Known model")),
		func(_ *http.Request, req codex.Request) (codex.Response, error) {
			if !testdir.ContainsText(req, "Retry me") {
				t.Error("unexpected request before overflow")
			}
			return codex.Response{}, &testdir.HTTPError{Status: 400, Body: `{"error":{"code":"context_length_exceeded"}}`}
		},
		testdir.Check(testdir.Text("New window"), func(req codex.Request) {
			if !testdir.ContainsText(req, "Retry me") || queries.Load() != 3 {
				t.Error("the request was not retried after refreshing the window")
			}
		}),
	))
	server := codexServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/backend-api/codex/models" {
			reply(w, r)
			return
		}
		n := queries.Add(1)
		window, extra := 100000, ""
		if n >= 2 {
			extra = `,{"slug":"fresh"}`
		}
		if n >= 3 {
			window = 200000
			extra += `,{"slug":"later"}`
		}
		fmt.Fprintf(w, `{"models":[{"slug":"chat","context_window":%d,"supported_reasoning_levels":[{"effort":"low"}]}%s]}`, window, extra)
	})
	if out, err := childCLI(t, home, profile, server, "models", "codex").CombinedOutput(); err != nil {
		t.Fatalf("initial catalog: %v: %s", err, out)
	}
	repo := projectRepo(t)
	c := startConsole(t, home, profile, server)
	events := c.events(t.Context(), "")
	path := c.createListedConversation(repo, "Hello", "", modelTarget("codex", "chat"))
	c.waitReply(events, path, "Known model")
	if n := queries.Load(); n != 1 {
		t.Fatalf("known model caused a catalog request: %d", n)
	}
	c.call("GET", usedModelsPath, nil, 200)
	c.waitUsedModels(events, "new model after chat", func(choices usedChoices) bool {
		return len(choices.Models) == 2 && choices.Models[1].Model == "fresh" && choices.Models[1].Used
	})
	path = c.createListedConversation(repo, "Retry me", "", modelTarget("codex", "chat"))
	c.waitReply(events, path, "New window")
	var choices usedChoices
	c.get(usedModelsPath, &choices)
	if len(choices.Models) != 3 || choices.Models[2].Model != "later" || !choices.Models[2].Used {
		t.Fatalf("new models after forced window refresh: %+v", choices)
	}
}

// Models a provider adds are enabled by default. A person can turn them off,
// except the models the roles use.
func TestUsedModelsSelection(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	roles := config.Roles{Orchestrator: []config.Target{modelTarget("codex", "planner")}}
	writeSettings(t, home, roles)
	testdir.WriteJSON(t, filepath.Join(profile, ".theora", "secrets", "codex-auth.json"), accountOAuth("codex"))
	var added atomic.Bool
	var queries atomic.Int32
	hold, release := make(chan struct{}, 1), make(chan struct{})
	finish := sync.OnceFunc(func() { close(release) })
	defer finish()
	server := codexServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/backend-api/codex/models" {
			http.NotFound(w, r)
			return
		}
		if queries.Add(1) == 1 {
			hold <- struct{}{}
			<-release
		}
		list := []string{"chat", "planner", "spare"}
		if added.Load() {
			list = append(list, "fresh")
		}
		var models []string
		for _, slug := range list {
			models = append(models, fmt.Sprintf(`{"slug":%q,"supported_reasoning_levels":[{"effort":"low"}]}`, slug))
		}
		io.WriteString(w, `{"models":[`+strings.Join(models, ",")+`]}`)
	})
	c := startConsole(t, home, profile, server)
	events := c.events(t.Context(), "")
	var first usedChoices
	c.get(usedModelsPath, &first)
	if len(first.Models) != 0 {
		t.Fatalf("before the first lookup: %+v", first)
	}
	receive(t, hold, consoleEvents{activity: c.activity}, "first codex lookup")
	c.call("GET", usedModelsPath, nil, 200)
	c.call("GET", usedModelsPath, nil, 200)
	finish()
	c.waitUsedModels(events, "first lookup", func(choices usedChoices) bool { return len(choices.Models) == 3 })
	if n := queries.Load(); n != 1 {
		t.Fatalf("lookups while one was running: %d", n)
	}
	check := func(choices usedChoices, want string) {
		t.Helper()
		var got []string
		for _, m := range choices.Models {
			mark := m.Model
			if !m.Used {
				mark = "-" + mark
			}
			if len(m.Roles) > 0 {
				mark += "(" + strings.Join(m.Roles, ",") + ")"
			}
			got = append(got, mark)
		}
		if strings.Join(got, " ") != want {
			t.Fatalf("used models: %s, want %s", strings.Join(got, " "), want)
		}
	}
	read := func() (choices usedChoices) {
		t.Helper()
		c.get(usedModelsPath, &choices)
		return choices
	}
	check(read(), "chat planner(orchestrator) spare")
	added.Store(true)
	var choices usedChoices
	if err := json.Unmarshal(c.call("POST", usedModelsPath+"/refresh", nil, 200), &choices); err != nil {
		t.Fatal(err)
	}
	check(choices, "chat fresh planner(orchestrator) spare")
	save := func(model string, used bool, status int) []byte {
		t.Helper()
		return c.call("PUT", usedModelsPath, map[string]any{"models": []config.ModelName{{Provider: "codex", Model: model}}, "used": used}, status)
	}
	batch := map[string]any{"models": []config.ModelName{{Provider: "codex", Model: "chat"}, {Provider: "codex", Model: "spare"}}, "used": false}
	c.call("PUT", usedModelsPath, batch, 200)
	if got := string(save("planner", false, 400)); !strings.Contains(got, "역할에서 빼야") {
		t.Fatalf("turning off a role model: %s", got)
	}
	save("missing", false, 400)
	check(read(), "-chat fresh planner(orchestrator) -spare")
	c.stop()
	c = startConsole(t, home, profile, server)
	check(read(), "-chat fresh planner(orchestrator) -spare")
	batch["used"] = true
	c.call("PUT", usedModelsPath, batch, 200)
	check(read(), "chat fresh planner(orchestrator) spare")
}

// A model whose list names no effort runs with none, in a role and in a conversation.
// A model whose list says nothing about effort needs one written, so a conversation cannot pick it.
func TestUsedModelsEffort(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	writeSettings(t, home, allRoles(modelTarget("codex", "chat")))
	testdir.WriteJSON(t, filepath.Join(profile, ".theora", "secrets", "codex-auth.json"), accountOAuth("codex"))
	reply := testdir.ModelHandler(t, testdir.ByModel(map[string]testdir.Answer{
		"chat":  testdir.Turns(testdir.Text("Hello from chat")),
		"plain": testdir.Turns(testdir.Text("Hello from plain")),
	}))
	server := codexServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/backend-api/codex/models" {
			io.WriteString(w, `{"models":[{"slug":"chat","context_window":100000,"supported_reasoning_levels":[{"effort":"low"}]},`+
				`{"slug":"plain","context_window":100000,"supported_reasoning_levels":[]},{"slug":"vague","context_window":100000},`+
				`{"slug":"tiered","context_window":100000,"supported_reasoning_levels":[{"effort":"low"}],"service_tiers":[{"id":"priority"}]}]}`)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		if bytes.Contains(body, []byte(`"model":"plain"`)) && bytes.Contains(body, []byte(`"reasoning"`)) {
			t.Errorf("a model without effort got reasoning settings: %s", body)
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		reply(w, r)
	})
	repo := projectRepo(t)
	c := startConsole(t, home, profile, server)
	var choices usedChoices
	if err := json.Unmarshal(c.call("POST", usedModelsPath+"/refresh", nil, 200), &choices); err != nil {
		t.Fatal(err)
	}
	efforts := map[string][]string{}
	for _, m := range choices.Models {
		efforts[m.Model] = m.Efforts
	}
	if p, v := efforts["plain"], efforts["vague"]; p == nil || len(p) != 0 || v != nil {
		t.Fatalf("none and unknown efforts: %+v", choices)
	}
	roles := allRoles(modelTarget("codex", "chat"))
	refused := func(reader config.Target, reason string) {
		t.Helper()
		roles.Reader = []config.Target{reader}
		if got := string(c.call("PUT", "/api/settings/roles", map[string]any{"roles": roles}, 400)); !strings.Contains(got, reason) {
			t.Fatalf("saving reader %+v: %s, want %s", reader, got, reason)
		}
	}
	refused(config.Target{Provider: "codex", Model: "chat"}, "(지원: low)")
	refused(config.Target{Provider: "codex", Model: "vague"}, "effort를 적어야 합니다")
	refused(config.Target{Provider: "codex", Model: "plain", Effort: "low"}, "(지원: 없음)")
	roles.Reader = []config.Target{{Provider: "codex", Model: "plain"}}
	c.call("PUT", "/api/settings/roles", map[string]any{"roles": roles}, 200)
	if out, err := childCLI(t, home, profile, server, "models", "codex").CombinedOutput(); err != nil || !strings.Contains(string(out), "codex/plain") {
		t.Fatalf("role with a model without effort: %v: %s", err, out)
	}
	events := c.events(t.Context(), "")
	path := c.createListedConversation(repo, "Hello", "", modelTarget("codex", "chat"))
	c.waitReply(events, path, "Hello from chat")
	c.call("PUT", path+"/model", config.Target{Provider: "codex", Model: "plain", Effort: "low"}, 400)
	c.call("PUT", path+"/model", config.Target{Provider: "codex", Model: "vague"}, 400)
	c.call("PUT", path+"/model", config.Target{Provider: "codex", Model: "plain"}, 200)
	c.sendMessage(path, "Again")
	c.waitReply(events, path, "Hello from plain")
	checkHandWrittenEfforts(t, c, home, profile, server, roles)
}

// A settings file written by hand loads; only the targets their model refuses fail, each
// role row says why, and they do not block saving the rest.
func checkHandWrittenEfforts(t *testing.T, c *testConsole, home, profile, server string, roles config.Roles) {
	t.Helper()
	roles.Reader = []config.Target{{Provider: "codex", Model: "plain", Effort: "low"}, {Provider: "codex", Model: "chat", Effort: "low"}}
	roles.Implementer = []config.Target{{Provider: "codex", Model: "vague", ContextWindow: 100000}}
	roles.Orchestrator = append(roles.Orchestrator, config.Target{Provider: "codex", Model: "chat", Effort: "low"})
	roles.Reviewer = []config.Target{{Provider: "codex", Model: "tiered", Effort: "low", ServiceTier: "flex"}}
	writeSettings(t, home, roles)
	reason := `effort "low"를 지원하지 않습니다(지원: 없음)`
	out, err := childCLI(t, home, profile, server, "models", "codex").CombinedOutput()
	if err == nil || !strings.Contains(string(out), "codex/plain 100000 → 실패: roles.reader: codex/plain: "+reason) || !strings.Contains(string(out), "codex/chat 100000 → 100000") {
		t.Fatalf("reading a reader effort the model does not take: %v: %s", err, out)
	}
	skipped := func() map[string]map[string]string {
		var settings struct {
			Problems map[string]map[string]string `json:"target_problems"`
		}
		c.get("/api/settings/roles", &settings)
		return settings.Problems
	}
	tier := `service_tier "flex"를 지원하지 않습니다(지원: priority)`
	if p := skipped(); len(p) != 3 || p["reader"]["codex/plain"] != reason || p["implementer"]["codex/vague"] != "목록이 effort를 알려 주지 않아 effort를 적어야 합니다" || p["reviewer"]["codex/tiered"] != tier {
		t.Fatalf("skipped targets: %+v", p)
	}
	// Targets already in the file do not block other saves, so they can be fixed one at a time.
	slices.Reverse(roles.Orchestrator)
	c.call("PUT", "/api/settings/roles", map[string]any{"roles": roles}, 200)
	roles.Reader[0].Effort = ""
	c.call("PUT", "/api/settings/roles", map[string]any{"roles": roles}, 200)
	if p := skipped(); len(p) != 2 || len(p["implementer"]) != 1 || len(p["reviewer"]) != 1 {
		t.Fatalf("skipped targets after one fix: %+v", p)
	}
	added := roles
	added.Reviewer = []config.Target{{Provider: "codex", Model: "chat"}}
	if got := string(c.call("PUT", "/api/settings/roles", map[string]any{"roles": added}, 400)); !strings.Contains(got, "1번째 대상 codex/chat: effort") {
		t.Fatalf("a new target the list refuses: %s", got)
	}
	retiered := roles
	retiered.Orchestrator = slices.Clone(roles.Orchestrator)
	retiered.Orchestrator[0].ServiceTier = "flex"
	retiered.Orchestrator[0].Model = "tiered"
	if got := string(c.call("PUT", "/api/settings/roles", map[string]any{"roles": retiered}, 400)); !strings.Contains(got, "1번째 대상 codex/tiered: "+strings.ReplaceAll(tier, `"`, `\"`)) {
		t.Fatalf("a changed target with a service tier the list refuses: %s", got)
	}
}
