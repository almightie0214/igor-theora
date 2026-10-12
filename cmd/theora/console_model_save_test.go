package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
)

func TestRolesSaveRejectsUnknownWindow(t *testing.T) {
	dir, c, h := modelConsole(t)
	c.models = emptyConsoleModels
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	var snapshot consoleRolesSnapshot
	if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &snapshot); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	snapshot.Roles["implementer"] = []config.Role{{Provider: "claude", Model: "claude-sonnet-5-5", Effort: "high"}}
	body, _ := json.Marshal(consoleRow{"revision": snapshot.Revision, "roles": snapshot.Roles})
	out := consolePost(h, "/settings/roles", string(body))
	if out.Code != 400 || !strings.Contains(out.Body.String(), "roles.implementer[0]: claude-sonnet-5-5의 context_tokens가 필요하다") {
		t.Fatal(out.Code, out.Body)
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Fatal("rejected save wrote file")
	}
	snapshot.Roles["implementer"][0].ContextTokens = 200000
	saveModelRoles(t, h, &snapshot)
	snapshot.Roles["implementer"] = []config.Role{{Provider: "claude", Model: "claude-opus-5-5", Effort: "high"}}
	saveModelRoles(t, h, &snapshot)
	checkCatalogModelSave(t)
}

func TestRolesSaveAcceptsListedWindow(t *testing.T) {
	for _, cached := range []bool{false, true} {
		dir, c, h := modelConsole(t)
		lookup := c.models
		calls := map[string]int{}
		c.models = func(ctx context.Context, project, provider string) (consoleModelList, error) {
			calls[provider]++
			return lookup(ctx, project, provider)
		}
		if cached {
			readModelResponse(t, h)
		}
		var snapshot consoleRolesSnapshot
		if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &snapshot); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"implementer", "reviewer", "maestro", "briefer", "designer"} {
			snapshot.Roles[name] = []config.Role{{Provider: "codex", Model: "gpt-6-astra", Effort: "high"}}
		}
		saveModelRoles(t, h, &snapshot)
		if calls["codex"] != 1 || !cached && calls["claude"] != 0 {
			t.Fatal(cached, calls)
		}
		snapshot.Roles["reviewer"] = []config.Role{{Provider: "claude", Model: "claude-fable-5-1", Effort: "high"}}
		saveModelRoles(t, h, &snapshot)
		snapshot.Roles["briefer"] = []config.Role{{Provider: "xai", Model: "grok-4.7", Effort: "high"}}
		saveModelRoles(t, h, &snapshot)
		saveModelRoles(t, h, &snapshot)
		if !reflect.DeepEqual(calls, map[string]int{"codex": 1, "claude": 1, "xai": 1}) {
			t.Fatal(cached, calls)
		}
		cfg, err := config.Load(filepath.Join(dir, ".theora", "config", "theora.json"))
		if err != nil || cfg.Roles.Reviewer.ContextTokens != 0 || cfg.Roles.Reviewer.Model != "claude-fable-5-1" {
			t.Fatal(cfg.Roles, err)
		}
		before, _ := os.ReadFile(filepath.Join(dir, ".theora", "config", "theora.json"))
		snapshot.Roles["reviewer"][0].Model = "claude-no-window"
		body, _ := json.Marshal(consoleRow{"revision": snapshot.Revision, "roles": snapshot.Roles})
		out := consolePost(h, "/settings/roles", string(body))
		after, _ := os.ReadFile(filepath.Join(dir, ".theora", "config", "theora.json"))
		if out.Code != 400 || !strings.Contains(out.Body.String(), "roles.reviewer[0]: claude-no-window") || !bytes.Equal(before, after) {
			t.Fatal(out.Code, out.Body)
		}
	}
}

func TestConsoleCatalogRefresh(t *testing.T) {
	_, c, h := modelConsole(t)
	readModelResponse(t, h)
	want := map[string]int{"gpt-6-astra": 872000, "gpt-6.1-sol": 872000, "claude-fable-5-1": 1000000, "claude-opus-5-5": 200000, "claude-sonnet-5-5": 1000000, "grok-4.7": 600000}
	if !reflect.DeepEqual(c.catalog, want) {
		t.Fatal(c.catalog)
	}
	c.models = func(context.Context, string, string) (consoleModelList, error) {
		return consoleModelList{}, errors.New("model list unavailable")
	}
	readModelResponse(t, h)
	if !reflect.DeepEqual(c.catalog, want) {
		t.Fatal("failed refresh lost windows", c.catalog)
	}
	c.models = func(_ context.Context, _ string, provider string) (consoleModelList, error) {
		if provider == "claude" {
			return consoleModelList{}, nil
		}
		return consoleModelList{}, errors.New("model list unavailable")
	}
	readModelResponse(t, h)
	delete(want, "claude-fable-5-1")
	delete(want, "claude-opus-5-5")
	delete(want, "claude-sonnet-5-5")
	if !reflect.DeepEqual(c.catalog, want) {
		t.Fatal("refresh did not replace just its provider", c.catalog)
	}
}

func TestRoleWindowCatalogAttempts(t *testing.T) {
	_, _, c, h := writeConsole(t)
	calls := 0
	failed := true
	c.models = func(context.Context, string, string) (consoleModelList, error) {
		calls++
		if failed {
			return consoleModelList{}, errors.New("model list unavailable")
		}
		return consoleModelList{}, nil
	}
	var snapshot consoleRolesSnapshot
	if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &snapshot); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"implementer", "reviewer", "maestro", "briefer", "designer"} {
		snapshot.Roles[name] = []config.Role{{Provider: "claude", Model: "claude-opus-4-5", Effort: "high"}}
	}
	saveModelRoles(t, h, &snapshot)
	if calls != 1 {
		t.Fatal("failed provider queried more than once in a save", calls)
	}
	failed = false
	saveModelRoles(t, h, &snapshot)
	if calls != 2 {
		t.Fatal("never-received provider was not queried", calls)
	}
	saveModelRoles(t, h, &snapshot)
	if calls != 2 {
		t.Fatal("successful empty catalog was queried again", calls)
	}
}

func TestRolesSaveRejectsInvalidProvider(t *testing.T) {
	for _, provider := range []string{"unknown", "../../../other/.theora/config/claude", `..\..\..\other\.theora\config\claude`} {
		for _, name := range []string{"implementer", "reviewer", "maestro", "briefer", "babysitter", "curator"} {
			for _, index := range []int{0, 1} {
				dir, _, c, h := writeConsole(t)
				calls := 0
				c.models = func(context.Context, string, string) (consoleModelList, error) {
					calls++
					return consoleModelList{}, nil
				}
				var snapshot consoleRolesSnapshot
				if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &snapshot); err != nil {
					t.Fatal(err)
				}
				entries := []config.Role{{Provider: "codex", Model: "gpt-6.1-sol", Effort: "high"}, {Provider: "claude", Model: "claude-opus-4-5", Effort: "high"}}
				entries[index] = config.Role{Provider: provider, Model: "test-model", Effort: "high", ContextTokens: 123}
				snapshot.Roles[name] = entries
				path := filepath.Join(dir, ".theora", "config", "theora.json")
				before, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				body, err := json.Marshal(consoleRow{"revision": snapshot.Revision, "roles": snapshot.Roles})
				if err != nil {
					t.Fatal(err)
				}
				out := consolePost(h, "/settings/roles", string(body))
				if out.Code != 400 || calls != 0 || !strings.Contains(out.Body.String(), "provider must be codex, claude, or xai") {
					t.Fatal(provider, name, index, out.Code, calls, out.Body)
				}
				after, err := os.ReadFile(path)
				if err != nil || !bytes.Equal(before, after) {
					t.Fatal("invalid provider changed file", err)
				}
			}
		}
	}
}

func TestRoleWindowChecksEveryEntry(t *testing.T) {
	dir, _, c, h := writeConsole(t)
	c.models = emptyConsoleModels
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	before, _ := os.ReadFile(path)
	for _, name := range []string{"implementer", "reviewer", "maestro", "briefer", "babysitter", "curator"} {
		var snapshot consoleRolesSnapshot
		if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &snapshot); err != nil {
			t.Fatal(err)
		}
		snapshot.Roles[name] = []config.Role{
			{Provider: "xai", Model: "grok-4.7", Effort: "high"},
			{Provider: "claude", Model: "claude-sonnet-5-5", Effort: "high"},
		}
		body, _ := json.Marshal(consoleRow{"revision": snapshot.Revision, "roles": snapshot.Roles})
		out := consolePost(h, "/settings/roles", string(body))
		if out.Code != 400 || !strings.Contains(out.Body.String(), "roles."+name+"[1]: claude-sonnet-5-5의 context_tokens가 필요하다") {
			t.Fatal(name, out.Code, out.Body)
		}
		after, _ := os.ReadFile(path)
		if !bytes.Equal(before, after) {
			t.Fatal("invalid later entry changed file", name)
		}
	}
}

func saveModelRoles(t *testing.T, h http.Handler, snapshot *consoleRolesSnapshot) {
	body, _ := json.Marshal(consoleRow{"revision": snapshot.Revision, "roles": snapshot.Roles})
	out := consolePost(h, "/settings/roles", string(body))
	if out.Code != 200 {
		t.Fatal(out.Code, out.Body)
	}
	var result struct{ Revision string }
	if err := json.Unmarshal(out.Body.Bytes(), &result); err != nil || result.Revision == "" {
		t.Fatal(err, out.Body)
	}
	snapshot.Revision = result.Revision
}

func checkCatalogModelSave(t *testing.T) {
	for _, cached := range []bool{false, true} {
		dir, c, h := modelConsole(t)
		lookup := c.models
		calls := 0
		c.models = func(ctx context.Context, project, provider string) (consoleModelList, error) {
			if provider == "codex" {
				calls++
			}
			return lookup(ctx, project, provider)
		}
		if cached {
			readModelResponse(t, h)
		}
		var snapshot consoleRolesSnapshot
		if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &snapshot); err != nil {
			t.Fatal(err)
		}
		snapshot.Roles["implementer"] = []config.Role{{Provider: "codex", Model: "gpt-6-astra", Effort: "high"}}
		saveModelRoles(t, h, &snapshot)
		if calls != 1 {
			t.Fatal("catalog not shared or not fetched once", cached, calls)
		}
		cfg, err := config.Load(filepath.Join(dir, ".theora", "config", "theora.json"))
		if err != nil || cfg.Roles.Implementer.ContextTokens != 0 || cfg.Roles.Implementer.Model != "gpt-6-astra" {
			t.Fatal(cfg.Roles, err)
		}
		saveModelRoles(t, h, &snapshot)
		if calls != 1 {
			t.Fatal("save fetched cached catalog", calls)
		}
	}
}

func TestConsoleShownModelsWrite(t *testing.T) {
	dir, _, _, h := writeConsole(t)
	var initial struct {
		Revision    string
		ModelsShown []string `json:"models_shown"`
	}
	if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &initial); err != nil {
		t.Fatal(err)
	}
	if initial.ModelsShown == nil || len(initial.ModelsShown) != 0 {
		t.Fatal(initial)
	}
	shown := []string{"claude:claude-opus-5-5", "codex:gpt-6-astra", "xai:grok-4.7"}
	body, _ := json.Marshal(consoleRow{"revision": initial.Revision, "shown": shown})
	out := consolePost(h, "/settings/models", string(body))
	if out.Code != 200 {
		t.Fatal(out.Code, out.Body)
	}
	var result struct{ Revision string }
	if err := json.Unmarshal(out.Body.Bytes(), &result); err != nil || result.Revision == initial.Revision {
		t.Fatal(result, err)
	}
	var after struct {
		Revision    string
		ModelsShown []string `json:"models_shown"`
	}
	if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &after); err != nil {
		t.Fatal(err)
	}
	if after.Revision != result.Revision || !reflect.DeepEqual(after.ModelsShown, shown) {
		t.Fatal(after)
	}
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	cfg, err := config.Load(path)
	if err != nil || !reflect.DeepEqual(cfg.Models.Shown, shown) {
		t.Fatal(cfg.Models, err)
	}
	if out := consolePost(h, "/settings/models", string(body)); out.Code != 409 {
		t.Fatal(out.Code, out.Body)
	}
	before, _ := os.ReadFile(path)
	body, _ = json.Marshal(consoleRow{"revision": result.Revision, "shown": []string{"foo:x"}})
	if out := consolePost(h, "/settings/models", string(body)); out.Code != 400 {
		t.Fatal(out.Code, out.Body)
	}
	unchanged, _ := os.ReadFile(path)
	if !bytes.Equal(before, unchanged) {
		t.Fatal("invalid shown changed file")
	}
	checkShownWriteAccess(t, h, string(body))
}

func checkShownWriteAccess(t *testing.T, h http.Handler, body string) {
	for _, tc := range []struct {
		method, host, origin, site string
		code                       int
	}{
		{"POST", "localhost:1234", "https://foreign.example", "", 403},
		{"POST", "foreign.example", "", "", 403},
		{"POST", "localhost:1234", "", "cross-site", 403},
		{"POST", "localhost:1234", "", "same-site", 403},
		{"GET", "localhost:1234", "", "", 405},
	} {
		req := httptest.NewRequest(tc.method, "http://"+tc.host+"/settings/models", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if tc.origin != "" {
			req.Header.Set("Origin", tc.origin)
		}
		if tc.site != "" {
			req.Header.Set("Sec-Fetch-Site", tc.site)
		}
		out := httptest.NewRecorder()
		h.ServeHTTP(out, req)
		if out.Code != tc.code {
			t.Fatal(tc, out.Code, out.Body)
		}
	}
}

func TestInitShownModels(t *testing.T) {
	dir := t.TempDir()
	if code, _, stderr := invoke(t, dir, "init"); code != 0 {
		t.Fatal(stderr)
	}
	data, err := os.ReadFile(filepath.Join(dir, ".theora", "config", "theora.json"))
	var fields struct {
		Models struct {
			Shown []string `json:"shown"`
		} `json:"models"`
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &fields); err != nil || fields.Models.Shown == nil || len(fields.Models.Shown) != 0 {
		t.Fatal(string(data), err)
	}
}
