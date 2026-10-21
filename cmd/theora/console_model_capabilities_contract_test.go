package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func caseConsoleModelCapabilities(t *testing.T) {
	dir, _, c, h := writeConsole(t)
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	const cfg = `{"roles":{"reviewer":{"provider":"codex","model":"saved","effort":"ultra","service_tier":"priority"}},"models":{"shown":["xai:kept"],"capabilities":{"xai:kept":{"context_tokens":4321}}}}`
	writeTestFile(t, path, cfg)
	c.models = capabilityModels(t, map[string]string{
		"/hive":   `{"data":[]}`,
		"/codex":  `{"models":[{"slug":"z","max_context_window":900,"supported_reasoning_levels":[{"effort":"ultra"},{"effort":"low"},{"effort":"max"},{"effort":"xhigh"},{"effort":"high"},{"effort":"medium"}],"service_tiers":[{"id":"priority","name":"Fast","description":"Additional usage"}]},{"slug":"a","max_context_window":800,"supported_reasoning_levels":[],"service_tiers":[]},{"slug":"no-window","supported_reasoning_levels":[{"effort":"high"}]},{"slug":"shared"}]}`,
		"/claude": `{"data":[{"id":"claude-new","max_input_tokens":1000000,"supported_reasoning_levels":[{"effort":"max"},{"effort":"high"}]},{"id":"claude-opus-9"}]}`,
		"/coral":  `{"data":[{"id":"deepseek","context_length":1048576,"reasoning":{"supported_efforts":["low","high","max"]}},{"id":"shared","context_length":777}]}`,
		"/xai":    `{"data":[{"id":"grok-max-ultra-fast","context_length":600000},{"id":"grok-new","context_length":700000,"supported_reasoning_levels":[{"effort":"high"},{"effort":"low"}],"service_tiers":[{"id":"actual-tier-id","name":"Fast"}]},{"id":"kept"}]}`,
	})
	got := readModelResponse(t, h)
	checkConsoleCapabilities(t, got)
	checkSavedModelEfforts(t)
	var settings struct{ Models map[string][]consoleModelItem }
	if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &settings); err != nil || !reflect.DeepEqual(settings.Models, map[string][]consoleModelItem{"codex": {}, "claude": {}, "xai": {{ID: "kept", ContextTokens: 4321, Listed: true}}, "coral": {}, "hive": {}}) {
		t.Fatal("cached metadata differs", settings, err)
	}
	checkCapabilityFailure(t, c, h)

	c.models = capabilityModels(t, map[string]string{"/codex": `{"models":[{"slug":"z","max_context_window":901}]}`, "/claude": `{"data":[]}`, "/xai": `{"data":[]}`, "/coral": `{"data":[]}`, "/hive": `{"data":[]}`})
	got = readModelResponse(t, h)
	if !got.Status["codex"].OK || !reflect.DeepEqual(got.Codex[2], consoleModelItem{ID: "z", ProviderTokens: 901, ContextTokens: 901, Listed: true}) {
		t.Fatal("old capability retained", got)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != cfg {
		t.Fatal("lookup changed stored selection", string(data), err)
	}
}

func checkSavedModelEfforts(t *testing.T) {
	dir, s, _, h := writeConsole(t)
	chat, _, err := s.AddDesignTurn(context.Background(), 0, store.DesignTurnInput{Text: "fixture"}, time.Now())
	designOK(t, err)
	for _, levels := range []string{``, `,"reasoning_efforts":[]`, `,"reasoning_efforts":["low","high"]`} {
		for _, effort := range []string{"max", "low", ""} {
			for _, saved := range []bool{false, true} {
				stored := "other"
				if saved && effort != "" {
					stored = effort
				}
				writeTestFile(t, filepath.Join(dir, ".theora", "config", "theora.json"), fmt.Sprintf(`{"roles":{"reviewer":{"provider":"claude","model":"opus","effort":%q}},"models":{"shown":["claude:opus"],"capabilities":{"claude:opus":{"context_tokens":1234%s}}}}`, stored, levels))
				code, text := 400, "모델 provider와 effort를 확인하세요"
				if effort != "" && (saved || levels == `` || effort == "low" && levels != `,"reasoning_efforts":[]`) {
					code, text = 200, `"effort":"`+effort+`"`
				}
				body := fmt.Sprintf(`{"chat":%d,"model":{"provider":"claude","model":"opus","effort":%q}}`, chat, effort)
				designStatus(t, consolePost(h, "/design/model", body), code, text)
			}
		}
	}
}

func capabilityModels(t *testing.T, bodies map[string]string) func(context.Context, string, string) (consoleModelList, error) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-access" {
			t.Error("missing model authentication")
		}
		w.Write([]byte(bodies[r.URL.Path]))
	}))
	t.Cleanup(server.Close)
	return func(ctx context.Context, _ string, provider string) (consoleModelList, error) {
		auth := &codex.Auth{Provider: provider, AccessToken: "test-access", ExpiresAt: time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)}
		opts := providerOptions(provider, auth)
		opts.ModelsURL, opts.CatalogURL = server.URL+"/"+provider, server.URL+"/"+provider
		return consoleModelNames(ctx, provider, auth, opts)
	}
}

func checkCapabilityFailure(t *testing.T, c *consoleControl, h http.Handler) {

	c.models = func(context.Context, string, string) (consoleModelList, error) {
		return consoleModelList{}, errors.New("catalog offline")
	}
	got := readModelResponse(t, h)
	for provider, items := range got.lists() {
		if got.Status[provider].OK || got.Status[provider].Error != "catalog offline" {
			t.Fatal(provider, got.Status)
		}
		for _, item := range items {
			if item.Listed || !item.CapabilityLookupFailed || !reflect.DeepEqual(item.ModelCapabilities, codex.ModelCapabilities{}) {
				t.Fatal("stale support after failure", provider, item)
			}
		}
	}
	if len(got.Codex) != 2 || got.Codex[1].ID != "saved" {
		t.Fatal("saved model disappeared", got.Codex)
	}
	var settings struct{ Models map[string][]consoleModelItem }
	if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &settings); err != nil || !reflect.DeepEqual(settings.Models, map[string][]consoleModelItem{"codex": {}, "claude": {}, "xai": {{ID: "kept", ContextTokens: 4321, Listed: true}}, "coral": {}, "hive": {}}) {
		t.Fatal("cached failure differs", settings, err)
	}
	if c.catalogByProvider["codex"]["z"] != 900 || c.catalogByProvider["xai"]["grok-new"] != 700000 {
		t.Fatal("failure lost context windows", c.catalogByProvider)
	}
}

func checkConsoleCapabilities(t *testing.T, got modelResponse) {
	want := map[string][]consoleModelItem{
		"hive": {},
		"codex": {
			{ID: "a", ProviderTokens: 800, ContextTokens: 800, Listed: true, ModelCapabilities: codex.ModelCapabilities{ReasoningEfforts: []string{}, ServiceTiers: []codex.ServiceTier{}}},
			{ID: "gpt-6.1-sol", ContextTokens: 1050000},
			{ID: "no-window", Listed: true, ModelCapabilities: codex.ModelCapabilities{ReasoningEfforts: []string{"high"}}},
			{ID: "saved"},
			{ID: "shared", Listed: true},
			{ID: "z", ProviderTokens: 900, ContextTokens: 900, Listed: true, ModelCapabilities: codex.ModelCapabilities{ReasoningEfforts: []string{"low", "medium", "high", "xhigh", "max"}, ServiceTiers: []codex.ServiceTier{{ID: "priority", Name: "Fast", Description: "Additional usage"}}}},
		},
		"coral": {
			{ID: "deepseek", ProviderTokens: 1048576, ContextTokens: 1048576, Listed: true, ModelCapabilities: codex.ModelCapabilities{ReasoningEfforts: []string{"low", "high", "max"}}},
			{ID: "shared", ProviderTokens: 777, ContextTokens: 777, Listed: true},
		},
		"claude": {
			{ID: "claude-new", ProviderTokens: 1000000, ContextTokens: 1000000, Listed: true, ModelCapabilities: codex.ModelCapabilities{ReasoningEfforts: []string{"high", "max"}}},
			{ID: "claude-opus-9", ContextTokens: 1000000, Listed: true},
		},
		"xai": {
			{ID: "grok-max-ultra-fast", ProviderTokens: 600000, ContextTokens: 600000, Listed: true},
			{ID: "grok-new", ProviderTokens: 700000, ContextTokens: 700000, Listed: true, ModelCapabilities: codex.ModelCapabilities{ReasoningEfforts: []string{"low", "high"}, ServiceTiers: []codex.ServiceTier{{ID: "actual-tier-id", Name: "Fast"}}}},
			{ID: "kept", ContextTokens: 4321, Listed: true},
		},
	}
	if !reflect.DeepEqual(got.lists(), want) {
		t.Fatalf("model order/context/support: got %#v; want %#v", got.lists(), want)
	}
	if len(got.Status) != len(want) {
		t.Fatal("provider statuses", got.Status)
	}
	for provider := range want {
		if !got.Status[provider].OK {
			t.Fatal(provider, got.Status[provider])
		}
	}
}
