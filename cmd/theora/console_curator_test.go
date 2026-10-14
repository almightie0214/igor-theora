package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
)

func TestConsoleSettingsCuratorCard(t *testing.T) {
	dir, _, c, h := writeConsole(t)
	views := servedConsoleText(t, h, "/static/views.js")
	requireConsoleText(t, views, "curator:'교훈 갱신", "export const offRoles=['babysitter','curator','retro'];")
	c.models = nil
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	var settings consoleRolesSnapshot
	if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &settings); err != nil {
		t.Fatal(err)
	}
	if entries, ok := settings.Roles["curator"]; !ok || len(entries) != 0 {
		t.Fatal(settings.Roles)
	}
	settings.Roles["curator"] = []config.Role{{Provider: "codex", Model: "gpt-6.1-sol", Effort: "high"}}
	body, _ := json.Marshal(consoleRow{"revision": settings.Revision, "roles": settings.Roles})
	if r := consolePost(h, "/settings/roles", string(body)); r.Code != 200 {
		t.Fatal(r.Code, r.Body)
	}
	cfg, err := config.Load(path)
	if err != nil || cfg.Roles.Curator.Model != "gpt-6.1-sol" || !rolesBlank(cfg.Roles.Babysitter) {
		t.Fatal(cfg.Roles, err)
	}
	if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &settings); err != nil {
		t.Fatal(err)
	}
	if len(settings.Roles["curator"]) != 1 {
		t.Fatal(settings.Roles)
	}
	settings.Roles["curator"] = []config.Role{}
	body, _ = json.Marshal(consoleRow{"revision": settings.Revision, "roles": settings.Roles})
	if r := consolePost(h, "/settings/roles", string(body)); r.Code != 200 {
		t.Fatal(r.Code, r.Body)
	}
	raw, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(raw), `"curator"`) {
		t.Fatal(string(raw), err)
	}
	settings.Roles["curator"] = nil
	for _, value := range []string{`{}`, `null`} {
		var roles map[string]json.RawMessage
		data, _ := json.Marshal(settings.Roles)
		_ = json.Unmarshal(data, &roles)
		roles["curator"] = json.RawMessage(value)
		body, _ = json.Marshal(consoleRow{"revision": settings.Revision, "roles": roles})
		if r := consolePost(h, "/settings/roles", string(body)); r.Code != 400 {
			t.Fatal(value, r.Code, r.Body)
		}
	}
}

func rolesBlank(role config.Role) bool {
	return role.Provider == "" && role.Model == "" && len(role.Fallback) == 0
}
