package main

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/almightie0214/igor-theora/core/config"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func caseRolesSaveRejectsUnknownWindow(t *testing.T) {
	dir, c, h := modelConsole(t)
	c.models = emptyConsoleModels
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	var snapshot consoleRolesSnapshot
	if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &snapshot); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	prior := snapshot.Roles["implementer"]
	snapshot.Roles["implementer"] = []config.Role{{Provider: "claude", Model: "claude-sonnet-5-5", Effort: "high"}}
	body, _ := json.Marshal(consoleRow{"role": "implementer", "before": prior, "entries": snapshot.Roles["implementer"]})
	out := consolePost(h, "/settings/roles", string(body))
	if out.Code != 400 || !strings.Contains(out.Body.String(), "roles.implementer[0]: claude-sonnet-5-5의 창을 모른다. 사용 모델에서 창을 적어라") {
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

func checkCatalogModelSave(t *testing.T) {
	for _, models := range []string{`{"shown":["codex:gpt-6-astra"],"capabilities":{"codex:gpt-6-astra":{"context_tokens":872000}}}`, `{"shown":["codex:gpt-6-astra"]}`, `{"shown":[]}`} {
		dir, c, h := modelConsole(t)
		cached := !strings.Contains(models, "capabilities")
		writeTestFile(t, filepath.Join(dir, ".theora", "config", "theora.json"), `{"models":`+models+`}`)
		lookup, calls := c.models, 0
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
		wantCalls := 0
		if cached {
			wantCalls = 1
		}
		if calls != wantCalls {
			t.Fatal("catalog not shared or not fetched once", cached, calls)
		}
		cfg, err := config.Load(filepath.Join(dir, ".theora", "config", "theora.json"))
		if err != nil || cfg.Roles.Implementer.ContextTokens != 0 || cfg.Roles.Implementer.Model != "gpt-6-astra" {
			t.Fatal(cfg.Roles, err)
		}
		saveModelRoles(t, h, &snapshot)
		if calls != wantCalls {
			t.Fatal("save fetched cached catalog", calls)
		}
	}
}

func saveModelRoles(t *testing.T, h http.Handler, snapshot *consoleRolesSnapshot) {
	var prior consoleRolesSnapshot
	if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &prior); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(consoleRow{"role": "implementer", "before": prior.Roles["implementer"], "entries": snapshot.Roles["implementer"]})
	if out := consolePost(h, "/settings/roles", string(body)); out.Code != 200 {
		t.Fatal(out.Code, out.Body)
	}
}
