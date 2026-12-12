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

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

const usedModelsPath = "/api/models/used"

type usedChoices struct {
	Models []struct {
		Provider, Model string
		Efforts         []string
		Used, New       bool
		Roles           []string
	}
	Problems  map[string]string
	QueriedAt *time.Time `json:"queried_at"`
}

func (c *testConsole) waitUsedModels(events <-chan consoleEvent, description string, ready func(usedChoices) bool) {
	c.t.Helper()
	for {
		if receive(c.t, events, nil, description).Kind == "settings" {
			var choices usedChoices
			c.get(usedModelsPath, &choices)
			if ready(choices) {
				return
			}
		}
	}
}

func TestUsedModelsDiscoverCatalog(t *testing.T) {
	t.Parallel()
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
	server := testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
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

// Models a provider adds come in used and marked new; a person turns off the rest,
// except the models the new-conversation default and the roles use.
func TestUsedModelsSelection(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	writeSettings(t, home, allRoles(modelTarget("codex", "chat")))
	testdir.WriteJSON(t, filepath.Join(profile, ".theora", "secrets", "codex-auth.json"), accountOAuth("codex"))
	var added atomic.Bool
	var queries atomic.Int32
	hold, release := make(chan struct{}, 1), make(chan struct{})
	finish := sync.OnceFunc(func() { close(release) })
	defer finish()
	server := testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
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
	if len(first.Models) != 0 || first.QueriedAt != nil {
		t.Fatalf("before the first lookup: %+v", first)
	}
	receive(t, hold, nil, "first codex lookup")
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
			if m.New {
				mark += "*"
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
	choices := read()
	check(choices, "chat planner(orchestrator) spare")
	if choices.QueriedAt == nil {
		t.Fatal("no lookup time after the lookup")
	}
	added.Store(true)
	choices = usedChoices{}
	if err := json.Unmarshal(c.call("POST", usedModelsPath+"/refresh", nil, 200), &choices); err != nil {
		t.Fatal(err)
	}
	check(choices, "chat fresh* planner(orchestrator) spare")
	save := func(model string, used bool, status int) []byte {
		t.Helper()
		return c.call("PUT", usedModelsPath, map[string]any{"provider": "codex", "model": model, "used": used}, status)
	}
	save("spare", false, 200)
	if got := string(save("chat", false, 400)); !strings.Contains(got, "기본 모델") {
		t.Fatalf("turning off the default: %s", got)
	}
	if got := string(save("planner", false, 400)); !strings.Contains(got, "역할에서 빼야") {
		t.Fatalf("turning off a role model: %s", got)
	}
	save("missing", false, 400)
	check(read(), "chat fresh* planner(orchestrator) -spare")
	c.stop()
	c = startConsole(t, home, profile, server)
	check(read(), "chat fresh planner(orchestrator) -spare")
	save("spare", true, 200)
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
	server := testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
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
	path := c.createConversation(repo, "Hello")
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
	if got := string(c.call("PUT", "/api/settings/roles", map[string]any{"roles": added}, 400)); !strings.Contains(got, "roles.reviewer: 1번째 대상 codex/chat: effort") {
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
