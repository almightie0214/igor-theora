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
	views := servedConsoleText(t, h, "/static/views.js")
	requireConsoleText(t, views, "export const offRoles=['curator','retro'];", "const left=['implementer','maestro','designer'], right=['reviewer','briefer'];", "for(const name of offRoles)(height(left)<=height(right)?left:right).push(name)")
	if strings.Contains(views, "babysitter") {
		t.Fatal("removed role still rendered")
	}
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

func TestProjectAddBabysitterOff(t *testing.T) {
	dir := outsideRepoDir(t)
	code, _, stderr := invoke(t, dir, "project", "add", dir)
	if code != 0 {
		t.Fatal(code, stderr)
	}
	data, err := os.ReadFile(filepath.Join(dir, ".theora", "config", "theora.json"))
	if err != nil || strings.Contains(string(data), `"babysitter"`) {
		t.Fatal(string(data), err)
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

func TestConsoleBabysitterAssets(t *testing.T) {
	_, _, _, h := writeConsole(t)
	js := servedConsoleText(t, h, "/static/console.js")
	views := servedConsoleText(t, h, "/static/views.js")
	for _, text := range []string{"for(const name of V.offRoles)if(document.querySelector(`[data-role=${name}]`)?.dataset.off==='true')roles[name]=[]", "[provider]||['low','medium','high']", "entries.push({provider:'',model:'',effort:'high'})"} {
		if !strings.Contains(js, text) {
			t.Fatal(text)
		}
	}
	bind := consoleTextSection(t, js, "function pickModel(", "function toggleFast(")
	requireConsoleText(t, bind, "if(V.offRoles.includes(card.dataset.role) && !value){offRole(card);return;}", "card.dataset.off='false';entry.dataset.model=value")
	off := consoleTextSection(t, js, "function offRole(", "function roleBadges(")
	requireConsoleSequence(t, off, "card.dataset.off='true'", "card.querySelector('.role-entries').innerHTML=V.roleEntry(card.dataset.role", "0,1,state.settings.models", "bindRoleEntries(card);roleChanged(card)")
	if strings.Contains(bind+off, ".length") {
		t.Fatal("explicit off must clear the entire list regardless of its length")
	}
	requireConsoleText(t, views, `data-off="${offRoles.includes(name)&&!roles[name].length}"`)
	for _, text := range []string{"curator:'교훈 갱신", "offRoles.includes(name)?option('','끄기'):''", "[{provider:'',model:'',effort:'high'}]"} {
		if !strings.Contains(views, text) {
			t.Fatal(text)
		}
	}
}
