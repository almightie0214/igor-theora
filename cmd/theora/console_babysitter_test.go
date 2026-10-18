package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

func TestConsoleSettingsSevenRoleCards(t *testing.T) {
	dir, _, c, h := writeConsole(t)
	c.models = nil
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	var roles map[string]json.RawMessage
	if err := json.Unmarshal(fields["roles"], &roles); err != nil {
		t.Fatal(err)
	}
	roles["babysitter"] = json.RawMessage(`{"provider":"codex","model":"old","effort":"high"}`)
	fields["roles"], _ = json.Marshal(roles)
	raw, _ = json.Marshal(fields)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	var settings consoleRolesSnapshot
	if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &settings); err != nil {
		t.Fatal(err)
	}
	if _, exists := settings.Roles["babysitter"]; exists || len(settings.Roles) != 7 {
		t.Fatal(settings.Roles)
	}
	// Old clients may still post the ignored key; every role save removes it.
	settings.Roles["babysitter"] = settings.Roles["maestro"]
	body, _ := json.Marshal(consoleRow{"revision": settings.Revision, "roles": settings.Roles})
	if r := consolePost(h, "/settings/roles", string(body)); r.Code != 200 {
		t.Fatal(r.Code, r.Body)
	}
	raw, err = os.ReadFile(path)
	if err != nil || strings.Contains(string(raw), `"babysitter"`) {
		t.Fatal(string(raw), err)
	}
	settings = consoleRolesSnapshot{}
	if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &settings); err != nil {
		t.Fatal(err)
	}
	if _, exists := settings.Roles["babysitter"]; exists || len(settings.Roles) != 7 {
		t.Fatal(settings.Roles)
	}
}

// The optional-role UI sends an empty list for off; both file keys disappear.
func TestConsoleOptionalRolesOff(t *testing.T) {
	dir, _, c, h := writeConsole(t)
	c.models = nil
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	var settings consoleRolesSnapshot
	if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &settings); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"curator", "retro"} {
		settings.Roles[name] = settings.Roles["implementer"]
	}
	saveModelRoles(t, h, &settings)
	for _, name := range []string{"curator", "retro"} {
		settings.Roles[name] = settings.Roles[name][:0]
	}
	saveModelRoles(t, h, &settings)
	raw, err := os.ReadFile(path)
	var saved struct{ Roles map[string]json.RawMessage }
	if err != nil || json.Unmarshal(raw, &saved) != nil || saved.Roles["curator"] != nil || saved.Roles["retro"] != nil {
		t.Fatal("optional roles still in file", string(raw), err)
	}
}

func TestUsageShowsWatchStage(t *testing.T) {
	dir, s := projectStore(t)
	h := uiHandler(s, dir, "127.0.0.1:1234", "127.0.0.1:1")
	var data struct {
		Rows  []consoleRow
		Total consoleRow
	}
	if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/usage?by=goal")), &data); err != nil {
		t.Fatal(err)
	}
	if len(data.Rows) != 0 {
		t.Fatal("idle watch visible", data)
	}
	// Historical rows are seeded explicitly; a fresh Open must not create them.
	db, err := sql.Open("sqlite", filepath.Join(dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO goals(id,title,spec,created_at) VALUES('theora-babysitter','Direction checks','Reserved for watch runs','2026-10-08T00:00:00Z'); INSERT INTO tasks(goal_id,id,title,spec,status,blocked_reason,created_at,updated_at) VALUES('theora-babysitter','babysitter','Direction checks','Reserved for watch runs','blocked','closed: reserved for watch runs','2026-10-08T00:00:00Z','2026-10-08T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 10, 8, 0, 0, 0, 0, time.UTC)
	id, err := s.StartRun(context.Background(), store.Run{GoalID: "theora-babysitter", TaskID: "babysitter", Stage: "watch", Round: 1, StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(context.Background(), id, "succeeded", "", `{"action":"ok"}`, store.Usage{Input: 50, Output: 10}, at); err != nil {
		t.Fatal(err)
	}
	for _, by := range []string{"stage", "goal"} {
		if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/usage?by="+by)), &data); err != nil {
			t.Fatal(err)
		}
		want := "watch"
		if by == "goal" {
			want = "theora-babysitter"
		}
		if len(data.Rows) != 1 || data.Rows[0]["id"] != want || data.Total["input"] != float64(50) {
			t.Fatal(data)
		}
	}
}
