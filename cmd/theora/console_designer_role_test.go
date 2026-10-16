package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
)

func TestRunDesignerRoleConfiguration(t *testing.T) {
	t.Parallel()
	role := config.Role{Provider: "xai", Model: "grok-4.7", Effort: "high"}
	roles := config.Roles{Implementer: role, Reviewer: role, Maestro: role, Briefer: role}
	roles.Designer = config.Role{Provider: "claude", Model: "draft-model", Effort: "low", ContextTokens: 12345, Fallback: []config.Role{{Provider: "codex", Model: "other-model", Effort: "high", ServiceTier: "priority", ContextTokens: 6789}}}
	calls := map[string]int{}
	client := func(provider string) (*codex.Client, error) { calls[provider]++; return nil, codex.ErrNotLoggedIn }
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	got, err := runRoles(context.Background(), roles, client, logger)
	if err != nil || got.Designer.Provider != "claude" || got.Designer.Model != "draft-model" || got.Designer.Effort != "low" || got.Designer.ContextTokens != 6789 {
		t.Fatal(got.Designer, err)
	}
	if !reflect.DeepEqual(got.Designer.Fallback, []codex.Target{{Provider: "codex", Model: "other-model", Effort: "high", ServiceTier: "priority"}}) || !reflect.DeepEqual(calls, map[string]int{"xai": 1, "claude": 1, "codex": 1}) {
		t.Fatal(got.Designer, calls)
	}
	roles.Designer.ContextTokens = 0
	if _, err := runRoles(context.Background(), roles, client, logger); err == nil || !strings.Contains(err.Error(), "roles.designer") {
		t.Fatal(err)
	}
}

func TestSettingsDesignerRoleCard(t *testing.T) {
	t.Parallel()
	dir, _, c, h := writeConsole(t)
	c.models = emptyConsoleModels
	c.wake = ""
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	entry := `{"provider":"xai","model":"grok-4.7","effort":"high","context_tokens":100000}`
	writeTestFile(t, path, `{"roles":{"maestro":[`+entry+`,{"provider":"codex","model":"gpt-6.1-sol","effort":"high"}]}}`)
	var settings consoleRolesSnapshot
	if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &settings); err != nil {
		t.Fatal(err)
	}
	if settings.Inherited["designer"] != "maestro" || !reflect.DeepEqual(settings.Roles["designer"], settings.Roles["maestro"]) || len(settings.Roles["designer"]) != 2 {
		t.Fatal(settings)
	}
	views := servedConsoleText(t, h, "/static/views.js")
	cards := consoleTextSection(t, views, "export function roleCards(", "export function telegramState(")
	requireConsoleText(t, cards, "${roleName(name)}", "designer:'설계 채팅에서 초안 작성'", "const left=['implementer','maestro','designer'], right=['reviewer','briefer']")
	if strings.Contains(consoleTextSection(t, views, "export const offRoles", "export function"), "designer") {
		t.Fatal("designer may not be turned off")
	}
	js := servedConsoleText(t, h, "/static/console.js")
	read := consoleTextSection(t, js, "function readRoles(", "function autosave(")
	requireConsoleSequence(t, read, "for(const name of ['maestro','briefer','designer'])", "parent=state.settings.roles_inherited?.[name]", "if(parent && card?.dataset.edited!=='true')roles[name]=roles[parent].map(r=>({...r}))")
	// Edit Designer, save, then use cached roles for a second unrelated save.
	// The navigation source checks verify removal of its inheritance link.
	settings.Roles["designer"][0].Model = "draft-model"
	saveModelRoles(t, h, &settings)
	delete(settings.Inherited, "designer")
	checkNavRoleFile(t, h, path, settings)
	settings.Roles["reviewer"][0].Effort = "low"
	saveModelRoles(t, h, &settings)
	cfg, err := config.Load(path)
	if err != nil || cfg.Roles.Designer.Model != "draft-model" {
		t.Fatal(cfg.Roles, err)
	}
	checkDesignerInvalidSettings(t, h, path, settings)
}

func checkDesignerInvalidSettings(t *testing.T, h http.Handler, path string, settings consoleRolesSnapshot) {
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{`[]`, `{}`, `[{"provider":"invalid","model":"m","effort":"high"}]`, `[{"provider":"xai","model":"unknown-model","effort":"high"}]`} {
		fields := map[string]json.RawMessage{}
		for name, list := range settings.Roles {
			fields[name], err = json.Marshal(list)
			if err != nil {
				t.Fatal(err)
			}
		}
		fields["designer"] = json.RawMessage(raw)
		body, err := json.Marshal(consoleRow{"revision": settings.Revision, "roles": fields})
		if err != nil {
			t.Fatal(err)
		}
		if out := consolePost(h, "/settings/roles", string(body)); out.Code != http.StatusBadRequest {
			t.Fatal(out.Code, out.Body)
		}
		after, err := os.ReadFile(path)
		if err != nil || string(after) != string(before) {
			t.Fatal("invalid designer changed config", err)
		}
	}
}
