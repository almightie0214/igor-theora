package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestConsoleSettingsBabysitterCard(t *testing.T) {
	dir, _, c, h := writeConsole(t)
	views := servedConsoleText(t, h, "/static/views.js")
	requireConsoleText(t, views, "export const offRoles=['babysitter','curator','retro'];", "offRoles.includes(name)?option('','끄기'):''", `data-pick="${esc(key)}"`, "babysitter:'방향 감독", "curator:'교훈 갱신", "for(const name of offRoles)(height(left)<=height(right)?left:right).push(name)")
	c.models = nil
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	var settings consoleRolesSnapshot
	if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &settings); err != nil {
		t.Fatal(err)
	}
	if entries, ok := settings.Roles["babysitter"]; !ok || len(entries) != 0 {
		t.Fatal(settings.Roles)
	}
	settings.Roles["babysitter"] = append(settings.Roles["maestro"], config.Role{Provider: "xai", Model: "grok-4.7", Effort: "high"})
	body, _ := json.Marshal(consoleRow{"revision": settings.Revision, "roles": settings.Roles})
	if r := consolePost(h, "/settings/roles", string(body)); r.Code != 200 {
		t.Fatal(r.Code, r.Body)
	}
	raw, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(raw), `"babysitter"`) {
		t.Fatal(string(raw), err)
	}
	if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &settings); err != nil {
		t.Fatal(err)
	}
	if len(settings.Roles["babysitter"]) != 2 {
		t.Fatal(settings.Roles)
	}
	settings.Roles["babysitter"] = []config.Role{}
	body, _ = json.Marshal(consoleRow{"revision": settings.Revision, "roles": settings.Roles})
	if r := consolePost(h, "/settings/roles", string(body)); r.Code != 200 {
		t.Fatal(r.Code, r.Body)
	}
	raw, err = os.ReadFile(path)
	if err != nil || strings.Contains(string(raw), `"babysitter"`) {
		t.Fatal(string(raw), err)
	}
}

func TestConsoleBabysitterInvalidList(t *testing.T) {
	_, _, _, h := writeConsole(t)
	var settings consoleRolesSnapshot
	if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &settings); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(settings.Roles)
	var roles map[string]json.RawMessage
	if err := json.Unmarshal(data, &roles); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{`null`, `{}`, `[{"provider":"xai"}]`} {
		roles["babysitter"] = json.RawMessage(raw)
		body, _ := json.Marshal(consoleRow{"revision": settings.Revision, "roles": roles})
		if r := consolePost(h, "/settings/roles", string(body)); r.Code != 400 {
			t.Fatal(raw, r.Code, r.Body)
		}
	}
}

func TestInitBabysitterOff(t *testing.T) {
	dir := t.TempDir()
	code, _, stderr := invoke(t, dir, "init")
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
	at := time.Date(2026, 10, 8, 0, 0, 0, 0, time.UTC)
	id, err := s.StartRun(context.Background(), store.Run{GoalID: store.WatchGoal, TaskID: store.WatchTask, Stage: "watch", Round: 1, StartedAt: at})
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
			want = store.WatchGoal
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
	for _, text := range []string{"babysitter:'방향 감독", "offRoles.includes(name)?option('','끄기'):''", "[{provider:'',model:'',effort:'high'}]"} {
		if !strings.Contains(views, text) {
			t.Fatal(text)
		}
	}
}
