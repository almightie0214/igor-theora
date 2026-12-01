package main

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
)

func TestSavedModelChoices(t *testing.T) {
	testHome(t)
	_, _, c, h := writeConsole(t)
	c.models = func(context.Context, string, string) (consoleModelList, error) {
		t.Error("saved choices queried provider")
		return consoleModelList{}, nil
	}
	path := settingsFileIn("theora.json")
	settings := designRead(t, h, "/api/settings")
	body := `{"revision":"` + settings["revision"].(string) + `","shown":["codex:chosen","xai:unknown"],"capabilities":{"codex:chosen":{"context_tokens":1234,"reasoning_efforts":["high"],"service_tiers":[{"id":"priority","name":"Fast","description":"extra"}]},"codex:hidden":{"context_tokens":9000}}}`
	designStatus(t, consolePost(h, "/settings/models", body), 200, "revision")
	designStatus(t, consolePost(h, "/settings/models", body), 409, "")
	cfg, err := config.ParseWith(path, []byte("{}"), []byte(readFileString(t, path)))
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
}
