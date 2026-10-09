package main

import (
	"bytes"
	"context"
	"encoding/json"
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

func TestRoleWindowChecksEveryEntry(t *testing.T) {
	dir, _, c, h := writeConsole(t)
	c.models = emptyConsoleModels
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	before, _ := os.ReadFile(path)
	for _, name := range []string{"implementer", "reviewer", "maestro", "briefer", "babysitter"} {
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
