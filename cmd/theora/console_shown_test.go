package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestSavedModelChoices(t *testing.T) {
	dir, _, c, h := writeConsole(t)
	c.models = func(context.Context, string, string) (consoleModelList, error) {
		t.Error("saved choices queried provider")
		return consoleModelList{}, nil
	}
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	settings := designRead(t, h, "/api/settings")
	body := `{"revision":"` + settings["revision"].(string) + `","shown":["codex:chosen","xai:unknown"],"capabilities":{"codex:chosen":{"context_tokens":1234,"reasoning_efforts":["high"],"service_tiers":[{"id":"priority","name":"Fast","description":"extra"}]},"codex:hidden":{"context_tokens":9000}}}`
	designStatus(t, consolePost(h, "/settings/models", body), 200, "revision")
	designStatus(t, consolePost(h, "/settings/models", body), 409, "")
	cfg, err := config.Load(path)
	if err != nil || len(cfg.Models.Capabilities) != 1 {
		t.Fatal(cfg.Models, err)
	}
	var saved struct {
		Models map[string][]consoleModelItem
		Shown  []string `json:"models_shown"`
	}
	if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &saved); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(saved.Models, consoleSavedModels(cfg.Models)) || !reflect.DeepEqual(saved.Shown, cfg.Models.Shown) {
		t.Fatal(saved)
	}
	// Neither an old live list nor role membership can add candidates or change windows.
	c.catalogByProvider = map[string]map[string]int{"codex": {"chosen": 9999}}
	raw, code, err := c.designModel(context.Background(), config.RoleWindow{Provider: "codex", Model: "chosen", Effort: "high", ServiceTier: "priority"})
	if code != 200 || err != nil || !strings.Contains(raw, `"context_tokens":1234`) {
		t.Fatal(raw, code, err)
	}
	for _, window := range []config.RoleWindow{
		{Provider: "codex", Model: "gpt-6.1-sol", Effort: "high"},
		{Provider: "codex", Model: "hidden", Effort: "high"},
		{Provider: "codex", Model: "chosen", Effort: "low"},
		{Provider: "codex", Model: "chosen", Effort: "high", ServiceTier: "other"},
		{Provider: "codex", Model: "chosen", Effort: "high", ContextTokens: 9999},
		{Provider: "xai", Model: "unknown", Effort: "high"},
	} {
		if _, code, err := c.designModel(context.Background(), window); code != 400 || err == nil {
			t.Fatal(window, code, err)
		}
	}
	window, err := designRoleWindow(config.Role{Provider: "codex", Model: "chosen", Effort: "high"}, cfg.Models)
	if err != nil || window.ContextTokens != 1234 {
		t.Fatal(window, err)
	}
	for _, fields := range []string{`"shown":["bad:x"]`, `"shown":["codex:chosen"],"capabilities":{"codex:chosen":{"context_tokens":-1}}`, `"capabilities":{"codex:chosen":{"unknown":1}}`} {
		revision := designRead(t, h, "/api/settings")["revision"].(string)
		designStatus(t, consolePost(h, "/settings/models", `{"revision":"`+revision+`",`+fields+`}`), 400, "")
	}
	checkSavedCompareModels(t)
}

// checkDesignCompareScope checks that a comparison registered for another
// project wakes that project's engine only, never the console's own.
func checkDesignCompareScope(t *testing.T) {
	a, sa := executionTestProject(t)
	b, sb, _ := compareFixture(t)
	if _, err := sb.SetRunControl(context.Background(), store.RunControl{Mode: store.ControlStopped}, nil); err != nil {
		t.Fatal(err)
	}
	setEndpointContract(t, b, 1)
	wakeB := readyConsoleExecution(t, b)
	wakeA := readyConsoleExecution(t, a)
	home := filepath.Join(a, "home")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b}})
	writeTestFile(t, filepath.Join(a, ".theora", "config", "theora.json"), `{"models":{"shown":["codex:first","claude:second","codex:other"],"capabilities":{"codex:first":{"context_tokens":400000},"claude:second":{"context_tokens":200000},"codex:other":{"context_tokens":300000}}}}`)
	signals := newConsoleSignals()
	c := newConsoleControl(context.Background(), a, "", signals)
	c.issues = testIssues()
	if address, err := projectWakeAddress(context.Background(), b, ""); err != nil || address == wakeAddress {
		t.Fatalf("requested project endpoint %q %v", address, err)
	}
	h := uiHandlerControl(sa, a, "127.0.0.1:1234", "", signals, c)
	id := consoleProjectSources(a).Sources[1].ID
	out := projectRequest(h, "POST", "/compare/add?project="+id, "application/json", string(comparePlanJSON("scope", "a", "b")))
	if out.Code != 200 {
		t.Fatal(out.Code, out.Body)
	}
	awaitSignal(t, wakeB)
	select {
	case <-wakeA:
		t.Fatal("compare add woke the console project")
	default:
	}
	if goals, err := sb.Goals(context.Background()); err != nil || !consoleHasGoal(goals, "theora-compare-scope") {
		t.Fatal("comparison did not land in the requested project", goals, err)
	}
}

func checkSavedCompareModels(t *testing.T) {
	dir, s, _ := compareFixture(t)
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	writeTestFile(t, path, `{"models":{"shown":["codex:first","claude:second","codex:other"],"capabilities":{"codex:first":{"context_tokens":400000},"claude:second":{"context_tokens":200000},"codex:other":{"context_tokens":300000}}}}`)
	c := &consoleControl{home: dir, models: func(context.Context, string, string) (consoleModelList, error) {
		t.Error("comparison queried provider")
		return consoleModelList{}, nil
	}}
	c.wakeEngine = func(string, string) {}
	target := consoleTarget{Path: dir, Store: s}
	plan := comparePlanJSON("saved", "a", "b")
	if _, code, err := c.compareAdd(context.Background(), plan, target); code != 200 || err != nil {
		t.Fatal(code, err)
	}
	// Same model id under different providers must keep the smaller real window.
	writeTestFile(t, path, `{"models":{"shown":["codex:first","claude:first","codex:other"],"capabilities":{"codex:first":{"context_tokens":100000},"claude:first":{"context_tokens":400000},"codex:other":{"context_tokens":300000}}}}`)
	shared := strings.ReplaceAll(string(comparePlanJSON("shared", "a", "b")), `"second"`, `"first"`)
	if _, code, err := c.compareAdd(context.Background(), []byte(shared), target); code != 200 || err != nil {
		t.Fatal(code, err)
	}
	tasks, err := s.Tasks(context.Background(), "theora-compare-shared")
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range tasks {
		var meta compareTaskMeta
		if err := json.Unmarshal([]byte(task.Compare), &meta); err != nil {
			t.Fatal(err)
		}
		if meta.Arm == "a" && meta.Role.ContextTokens != 100000 {
			t.Fatal(meta)
		}
	}
	// A fallback arm outside the saved list is rejected, even with an explicit window.
	bad := strings.ReplaceAll(string(comparePlanJSON("outside", "a", "b")), `"second"`, `"outside"`)
	if _, code, err := c.compareAdd(context.Background(), []byte(bad), target); code != 400 || err == nil {
		t.Fatal(code, err)
	}
}
