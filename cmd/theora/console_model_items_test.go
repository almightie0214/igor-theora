package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/claude"
	"github.com/almightie0214/igor-theora/core/codex"
)

func emptyConsoleModels(context.Context, string, string) (consoleModelList, error) {
	return consoleModelList{}, nil
}

type modelResponse struct {
	Codex  []consoleModelItem            `json:"codex"`
	Claude []consoleModelItem            `json:"claude"`
	XAI    []consoleModelItem            `json:"xai"`
	Status map[string]consoleModelStatus `json:"status"`
}

func (r modelResponse) lists() map[string][]consoleModelItem {
	return map[string][]consoleModelItem{"codex": r.Codex, "claude": r.Claude, "xai": r.XAI}
}

func readModelResponse(t *testing.T, h http.Handler) modelResponse {
	var result modelResponse
	if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings/models")), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func modelConsole(t *testing.T) (string, *consoleControl, http.Handler) {
	dir, _, c, h := writeConsole(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-access" {
			t.Error("missing bearer")
		}
		switch r.URL.Path {
		case "/codex":
			w.Write([]byte(`{"models":[{"slug":"gpt-6-astra","max_context_window":872000},{"slug":"gpt-6.1-sol","max_context_window":872000}]}`))
		case "/claude":
			if r.Header.Get("anthropic-version") != "2023-06-01" || !strings.Contains(r.Header.Get("anthropic-beta"), "oauth-2025-04-20") || r.Header.Get("User-Agent") != "claude-cli/test" {
				t.Error("missing Claude headers", r.Header)
			}
			w.Write([]byte(`{"data":[{"id":"claude-opus-5-5","max_input_tokens":200000},{"id":"claude-sonnet-5-5","max_input_tokens":1000000},{"id":"claude-fable-5-1","max_input_tokens":1000000},{"id":"claude-no-window"}]}`))
		case "/xai":
			w.Write([]byte(`{"data":[{"id":"grok-4.7","context_length":600000},{"id":"grok-unknown"}]}`))
		default:
			t.Error("unexpected endpoint", r.URL)
			http.Error(w, "unexpected", 500)
		}
	}))
	t.Cleanup(server.Close)
	c.models = func(ctx context.Context, project, provider string) (consoleModelList, error) {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 10*time.Second {
			t.Error("missing lookup deadline")
		}
		auth := &codex.Auth{Provider: provider, AccessToken: "test-access", UserAgent: "claude-cli/test", ExpiresAt: time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)}
		opts := codex.CodexOptions(auth)
		if provider == "claude" {
			opts = claude.Options(auth)
		}
		if provider == "xai" {
			opts = codex.XAIOptions()
		}
		opts.ModelsURL = server.URL + "/" + provider
		opts.CatalogURL = server.URL + "/" + provider
		opts.TokenURL = server.URL + "/unexpected-refresh"
		return consoleModelNames(ctx, provider, auth, opts)
	}
	return dir, c, h
}

func TestConsoleModelItemsReadID(t *testing.T) {
	_, _, _, h := writeConsole(t)
	views := servedConsoleText(t, h, "/static/views.js")
	js := servedConsoleText(t, h, "/static/console.js")
	requireConsoleText(t, views, "(models[provider]||[]).map(m=>[m.id,m])", "esc(m.id)")
	requireConsoleText(t, js, "V.modelMenu(", "state.settings.models")
	for _, text := range []string{views, js} {
		if strings.Contains(text, "...(models[r.provider]||[])]") || strings.Contains(text, "...(state.settings.models[provider]||[])]") {
			t.Fatal("object used as an option")
		}
	}
}

func TestSettingsModelsIncludeClaude(t *testing.T) {
	_, _, h := modelConsole(t)
	got := readModelResponse(t, h)
	want := []consoleModelItem{{ID: "claude-fable-5-1", ContextTokens: 1000000, Listed: true}, {ID: "claude-no-window", Listed: true}, {ID: "claude-opus-5-5", ContextTokens: 200000, Listed: true}, {ID: "claude-sonnet-5-5", ContextTokens: 1000000, Listed: true}}
	if !reflect.DeepEqual(got.Claude, want) || !got.Status["claude"].OK {
		t.Fatal(got)
	}
}

func TestSettingsModelsCarryContextTokens(t *testing.T) {
	dir, _, h := modelConsole(t)
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	writeTestFile(t, path, `{"roles":{"implementer":{"provider":"codex","model":"gpt-6-astra","effort":"high","context_tokens":123},"reviewer":{"provider":"claude","model":"claude-opus-5-5","effort":"high"},"briefer":{"provider":"xai","model":"grok-4.7","effort":"high"}}}`)
	var before struct {
		Models map[string][]consoleModelItem
		Status json.RawMessage
	}
	if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &before); err != nil {
		t.Fatal(err)
	}
	if before.Models["codex"][0].ContextTokens != 0 || before.Models["codex"][0].Listed || before.Status != nil {
		t.Fatal(before)
	}
	got := readModelResponse(t, h)
	if !reflect.DeepEqual(got.Codex, []consoleModelItem{{ID: "gpt-6-astra", ContextTokens: 872000, Listed: true}, {ID: "gpt-6.1-sol", ContextTokens: 872000, Listed: true}}) {
		t.Fatal(got.Codex)
	}
	if got.Claude[0].ContextTokens != 1000000 || got.Claude[1].ContextTokens != 0 || got.Claude[2].ContextTokens != 200000 || got.Claude[3].ContextTokens != 1000000 || got.XAI[0].ContextTokens != 600000 || got.XAI[1].ContextTokens != 0 {
		t.Fatal(got)
	}
	var after struct {
		Models map[string][]consoleModelItem
		Status json.RawMessage
	}
	if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &after); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(after.Models, got.lists()) || after.Status != nil {
		t.Fatal(after)
	}
}

func TestSettingsModelsListedFlag(t *testing.T) {
	dir, c, h := modelConsole(t)
	writeTestFile(t, filepath.Join(dir, ".theora", "config", "theora.json"), `{"roles":{"reviewer":{"provider":"claude","model":"claude-opus-gone","effort":"high"}}}`)
	got := readModelResponse(t, h)
	want := []consoleModelItem{{ID: "claude-fable-5-1", ContextTokens: 1000000, Listed: true}, {ID: "claude-no-window", Listed: true}, {ID: "claude-opus-5-5", ContextTokens: 200000, Listed: true}, {ID: "claude-opus-gone", ContextTokens: 1000000}, {ID: "claude-sonnet-5-5", ContextTokens: 1000000, Listed: true}}
	if !reflect.DeepEqual(got.Claude, want) {
		t.Fatal(got.Claude)
	}
	c.models = consoleModels // Temporary project has no credentials; no external request can be made.
	got = readModelResponse(t, h)
	if !reflect.DeepEqual(got.Claude, []consoleModelItem{{ID: "claude-opus-gone", ContextTokens: 1000000, CapabilityLookupFailed: true}}) {
		t.Fatal(got)
	}
	var settings struct{ Models map[string][]consoleModelItem }
	if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &settings); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(settings.Models["claude"], got.Claude) || settings.Models["codex"][0].Listed || settings.Models["codex"][0].ContextTokens != 872000 {
		t.Fatal("last good catalog was lost or failed list was kept", settings)
	}
}

func TestSettingsModelsStatus(t *testing.T) {
	dir, c, h := modelConsole(t)
	// No configured Claude model, but its successful empty list still has status.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data":[]}`))
	}))
	defer server.Close()
	c.models = func(ctx context.Context, _ string, provider string) (consoleModelList, error) {
		if provider == "codex" {
			return consoleModelList{Catalog: map[string]int{}}, nil
		}
		auth := &codex.Auth{Provider: provider, AccessToken: "test-access", ExpiresAt: time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)}
		opts := claude.Options(auth)
		opts.ModelsURL = server.URL
		return consoleModelNames(ctx, provider, auth, opts)
	}
	got := readModelResponse(t, h)
	for provider, state := range got.Status {
		if !state.OK || state.Error != "" {
			t.Fatal(provider, state)
		}
	}
	if len(got.Status) != 3 || got.Claude == nil || len(got.Claude) != 0 {
		t.Fatal(got)
	}
	c.models = consoleModels
	got = readModelResponse(t, h)
	for provider, state := range got.Status {
		if state.OK || state.Error == "" {
			t.Fatal(provider, state)
		}
	}
	checkModelErrors(t, dir, c, h)
}

func TestSettingsModelsStatusAuthReadError(t *testing.T) {
	dir, _, c, h := writeConsole(t)
	c.models = consoleModels
	writeTestFile(t, filepath.Join(dir, ".theora", "config", "theora.json"), `{"roles":{"reviewer":{"provider":"claude","model":"claude-sonnet-5-5","effort":"high"}}}`)
	for _, provider := range []string{"codex", "claude", "xai"} {
		path := filepath.Join(dir, ".theora", "config", provider+"-auth.json")
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	got := readModelResponse(t, h)
	for _, provider := range []string{"codex", "claude", "xai"} {
		state := got.Status[provider]
		const prefix = "read authentication file: "
		if state.OK || !strings.HasPrefix(state.Error, prefix) || len(state.Error) <= len(prefix) {
			t.Fatal("missing file read failure cause", provider, state)
		}
		if strings.Contains(state.Error, dir) || strings.Contains(state.Error, provider+"-auth.json") || strings.ContainsAny(state.Error, "\r\n") {
			t.Fatal("file read failure leaked path or was not one line", provider, state)
		}
	}
	if !reflect.DeepEqual(got.Claude, []consoleModelItem{{ID: "claude-sonnet-5-5", CapabilityLookupFailed: true}}) {
		t.Fatal("file read failure did not retain configured model", got.Claude)
	}
}

func checkModelErrors(t *testing.T, dir string, c *consoleControl, h http.Handler) {
	writeTestFile(t, filepath.Join(dir, ".theora", "config", "theora.json"), `{"roles":{"reviewer":{"provider":"claude","model":"claude-sonnet-5-5","effort":"high"}}}`)
	for _, expired := range []bool{false, true} {
		requests := 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requests++
			http.Error(w, "test-access\ntest-refresh", 500)
		}))
		auth := &codex.Auth{Provider: "claude", AccessToken: "test-access", RefreshToken: "test-refresh", ExpiresAt: time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)}
		if expired {
			auth.ExpiresAt = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
		}
		c.models = func(ctx context.Context, _ string, provider string) (consoleModelList, error) {
			if provider != "claude" {
				return consoleModelList{}, nil
			}
			opts := claude.Options(auth)
			opts.ModelsURL, opts.TokenURL = server.URL, server.URL
			return consoleModelNames(ctx, provider, auth, opts)
		}
		got := readModelResponse(t, h)
		server.Close()
		state := got.Status["claude"]
		if state.OK || state.Error == "" || strings.ContainsAny(state.Error, "\r\n") || strings.Contains(state.Error, "test-access") || strings.Contains(state.Error, "test-refresh") {
			t.Fatal(state)
		}
		wantRequests := 1
		if expired {
			wantRequests = 0
		}
		if requests != wantRequests || !reflect.DeepEqual(got.Claude, []consoleModelItem{{ID: "claude-sonnet-5-5", CapabilityLookupFailed: true}}) {
			t.Fatal(requests, got)
		}
	}
}

func TestSettingsModelsRetryAfterEngineRefresh(t *testing.T) {
	for _, tc := range []struct{ name, expires string }{
		{"expired", "2000-01-01T00:00:00Z"},
		{"rejected before expiry", "2099-01-01T00:00:00Z"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, _, c, h := writeConsole(t)
			auth := filepath.Join(dir, ".theora", "config", "claude-auth.json")
			saved := func(token, agent, expires string) {
				writeTestFile(t, auth, `{"provider":"claude","access_token":"`+token+`","refresh_token":"r","user_agent":"`+agent+`","expires_at":"`+expires+`"}`)
			}
			saved("old", "claude-cli/1", tc.expires)
			if err := writeParentState(dir, parentState{PID: os.Getpid()}); err != nil {
				t.Fatal(err)
			}
			address, accepted := quotaListener(t)
			c.wake = address
			go func() {
				select {
				case <-accepted:
				case <-time.After(45 * time.Second):
					return
				}
				// The quota pass first saves a newer User-Agent with the old token, then the refresh.
				saved("old", "claude-cli/2", tc.expires)
				time.Sleep(500 * time.Millisecond)
				saved("new", "claude-cli/2", "2099-01-01T00:00:00Z")
			}()
			calls := 0
			c.models = func(_ context.Context, _ string, provider string) (consoleModelList, error) {
				if provider != "claude" {
					return consoleModelList{}, nil
				}
				calls++
				if a, err := codex.LoadAuth(auth); err != nil || a.AccessToken != "new" {
					return consoleModelList{}, codex.ErrTokenExpired
				}
				return consoleModelList{IDs: []string{"claude-opus-5-5"}}, nil
			}
			got := readModelResponse(t, h)
			if !got.Status["claude"].OK || calls != 2 || len(got.Claude) != 1 {
				t.Fatal(calls, got)
			}
			if _, err := os.Stat(runtimePath(dir, "quota")); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestSettingsModelsRetryWhenAlreadyRefreshed(t *testing.T) {
	dir, _, c, h := writeConsole(t)
	auth := filepath.Join(dir, ".theora", "config", "xai-auth.json")
	writeTestFile(t, auth, `{"provider":"xai","access_token":"old","refresh_token":"r","expires_at":"2000-01-01T00:00:00Z"}`)
	calls := 0
	c.models = func(_ context.Context, _ string, provider string) (consoleModelList, error) {
		if provider != "xai" {
			return consoleModelList{}, nil
		}
		calls++
		if calls == 1 {
			// A quota pass refreshes the file after this query read it; the engine is not running.
			writeTestFile(t, auth, `{"provider":"xai","access_token":"new","refresh_token":"r","expires_at":"2099-01-01T00:00:00Z"}`)
			return consoleModelList{}, codex.ErrTokenExpired
		}
		return consoleModelList{IDs: []string{"grok-4.7"}}, nil
	}
	got := readModelResponse(t, h)
	if !got.Status["xai"].OK || calls != 2 {
		t.Fatal(calls, got)
	}
	if _, err := os.Stat(runtimePath(dir, "quota")); !os.IsNotExist(err) {
		t.Fatal("no quota signal without a running engine", err)
	}
}
