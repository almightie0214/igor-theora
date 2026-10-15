package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/claude"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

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
		opts := codex.CodexOptions(auth)
		if provider == "claude" {
			opts = claude.Options(auth)
		} else if provider == "xai" {
			opts = codex.XAIOptions()
		}
		opts.ModelsURL, opts.CatalogURL = server.URL+"/"+provider, server.URL+"/"+provider
		return consoleModelNames(ctx, provider, auth, opts)
	}
}

func TestConsoleModelCapabilities(t *testing.T) {
	dir, _, c, h := writeConsole(t)
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	const cfg = `{"roles":{"designer":{"provider":"codex","model":"saved","effort":"ultra","service_tier":"priority","context_tokens":123}}}`
	writeTestFile(t, path, cfg)
	c.models = capabilityModels(t, map[string]string{
		"/codex":  `{"models":[{"slug":"z","max_context_window":900,"supported_reasoning_levels":[{"effort":"ultra"},{"effort":"low"},{"effort":"max"},{"effort":"xhigh"},{"effort":"high"},{"effort":"medium"}],"service_tiers":[{"id":"priority","name":"Fast","description":"Additional usage"}]},{"slug":"a","max_context_window":800,"supported_reasoning_levels":[],"service_tiers":[]},{"slug":"no-window","supported_reasoning_levels":[{"effort":"high"}]}]}`,
		"/claude": `{"data":[{"id":"claude-new","max_input_tokens":1000000,"supported_reasoning_levels":[{"effort":"max"},{"effort":"high"}]}]}`,
		"/xai":    `{"data":[{"id":"grok-max-ultra-fast","context_length":600000},{"id":"grok-new","context_length":700000,"supported_reasoning_levels":[{"effort":"high"},{"effort":"low"}],"service_tiers":[{"id":"actual-tier-id","name":"Fast"}]}]}`,
	})
	got := readModelResponse(t, h)
	checkConsoleCapabilities(t, got)
	var settings struct{ Models map[string][]consoleModelItem }
	if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &settings); err != nil || !reflect.DeepEqual(settings.Models, got.lists()) {
		t.Fatal("cached metadata differs", settings, err)
	}
	checkCapabilityFailure(t, c, h)
	// A new successful connection without metadata also clears old support.
	c.models = capabilityModels(t, map[string]string{"/codex": `{"models":[{"slug":"z","max_context_window":901}]}`, "/claude": `{"data":[]}`, "/xai": `{"data":[]}`})
	got = readModelResponse(t, h)
	if !got.Status["codex"].OK || !reflect.DeepEqual(got.Codex[2], consoleModelItem{ID: "z", ContextTokens: 901, Listed: true}) {
		t.Fatal("old capability retained", got)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != cfg {
		t.Fatal("lookup changed stored selection", string(data), err)
	}
}

func checkConsoleCapabilities(t *testing.T, got modelResponse) {
	want := map[string][]consoleModelItem{
		"codex": {
			{ID: "a", ContextTokens: 800, Listed: true, ModelCapabilities: codex.ModelCapabilities{ReasoningEfforts: []string{}, ServiceTiers: []codex.ServiceTier{}}},
			{ID: "gpt-6.1-sol", ContextTokens: 1050000},
			{ID: "no-window", Listed: true, ModelCapabilities: codex.ModelCapabilities{ReasoningEfforts: []string{"high"}}},
			{ID: "saved"},
			{ID: "z", ContextTokens: 900, Listed: true, ModelCapabilities: codex.ModelCapabilities{ReasoningEfforts: []string{"low", "medium", "high", "xhigh", "max", "ultra"}, ServiceTiers: []codex.ServiceTier{{ID: "priority", Name: "Fast", Description: "Additional usage"}}}},
		},
		"claude": {{ID: "claude-new", ContextTokens: 1000000, Listed: true, ModelCapabilities: codex.ModelCapabilities{ReasoningEfforts: []string{"high", "max"}}}},
		"xai": {
			{ID: "grok-max-ultra-fast", ContextTokens: 600000, Listed: true},
			{ID: "grok-new", ContextTokens: 700000, Listed: true, ModelCapabilities: codex.ModelCapabilities{ReasoningEfforts: []string{"low", "high"}, ServiceTiers: []codex.ServiceTier{{ID: "actual-tier-id", Name: "Fast"}}}},
		},
	}
	if !reflect.DeepEqual(got.lists(), want) {
		t.Fatalf("model order/context/support: got %#v; want %#v", got.lists(), want)
	}
	for provider, status := range got.Status {
		if !status.OK {
			t.Fatal(provider, status)
		}
	}
}

func checkCapabilityFailure(t *testing.T, c *consoleControl, h http.Handler) {
	// A failed current lookup must not advertise the previous connection's support.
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
	if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &settings); err != nil || !reflect.DeepEqual(settings.Models, got.lists()) {
		t.Fatal("cached failure differs", settings, err)
	}
	if c.catalog["z"] != 900 || c.catalog["grok-new"] != 700000 {
		t.Fatal("failure lost context windows", c.catalog)
	}
}

func checkUnknownRoleSend(t *testing.T, s *store.Store, h http.Handler) {
	r := consolePost(h, "/design/send", `{"text":"use my existing role"}`)
	if r.Code != 200 {
		t.Fatal("unknown capability blocked role send", r.Code, r.Body)
	}
	var ids struct{ Chat, Turn int64 }
	if err := json.Unmarshal(r.Body.Bytes(), &ids); err != nil {
		t.Fatal(err)
	}
	chat, turns, err := s.DesignChat(context.Background(), ids.Chat)
	if err != nil || !chat.Pending || len(turns) != 1 || turns[0].ID != ids.Turn || turns[0].Model != `{"provider":"codex","model":"saved-max-ultra-fast","effort":"ultra","service_tier":"priority","context_tokens":123}` || turns[0].Text != "use my existing role" {
		t.Fatal("role path not admitted durably", chat, turns, err)
	}
}

func TestConsoleUnknownCapability(t *testing.T) {
	for _, failed := range []bool{false, true} {
		t.Run(map[bool]string{false: "absent", true: "lookup failed"}[failed], func(t *testing.T) {
			dir, s, c, h := writeConsole(t)
			path := filepath.Join(dir, ".theora", "config", "theora.json")
			writeTestFile(t, path, `{"roles":{"designer":{"provider":"codex","model":"saved-max-ultra-fast","effort":"ultra","service_tier":"priority","context_tokens":123}}}`)
			c.models = capabilityModels(t, map[string]string{"/codex": `{"models":[{"slug":"saved-max-ultra-fast","max_context_window":123}]}`, "/claude": `{"data":[]}`, "/xai": `{"data":[]}`})
			if failed {
				c.models = func(context.Context, string, string) (consoleModelList, error) {
					return consoleModelList{}, errors.New("offline")
				}
			}
			got := readModelResponse(t, h)
			for _, item := range got.Codex {
				if item.ReasoningEfforts != nil || item.ServiceTiers != nil || item.CapabilityLookupFailed != failed {
					t.Fatal("unconfirmed new controls exposed", item)
				}
			}
			var settings consoleRolesSnapshot
			if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &settings); err != nil {
				t.Fatal(err)
			}
			want := config.Role{Provider: "codex", Model: "saved-max-ultra-fast", Effort: "ultra", ServiceTier: "priority", ContextTokens: 123}
			if !reflect.DeepEqual(settings.Roles["designer"], []config.Role{want}) {
				t.Fatal("saved selection changed", settings.Roles)
			}
			body, err := json.Marshal(consoleRow{"revision": settings.Revision, "roles": settings.Roles})
			if err != nil {
				t.Fatal(err)
			}
			if r := consolePost(h, "/settings/roles", string(body)); r.Code != 200 {
				t.Fatal("unknown capability blocked existing role save", r.Code, r.Body)
			}
			cfg, err := config.Load(path)
			if err != nil || !reflect.DeepEqual(cfg.Roles.Designer, want) {
				t.Fatal("stored selection lost", cfg, err)
			}
			c.wakeSettings = func(string) {}
			checkUnknownRoleSend(t, s, h)
		})
	}
}
