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
	requireConsoleText(t, views, "name==='babysitter'?'끄기':'모델 선택'", `<option value=""`, "babysitter:'방향 감독", "['implementer','maestro','babysitter']")
	c.models = nil
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	var settings consoleRolesSnapshot
	if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &settings); err != nil {
		t.Fatal(err)
	}
	if entries, ok := settings.Roles["babysitter"]; !ok || len(entries) != 0 {
		t.Fatal(settings.Roles)
	}
	settings.Roles["babysitter"] = settings.Roles["maestro"]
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
	if len(settings.Roles["babysitter"]) != 1 {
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
	for _, text := range []string{"roles.babysitter.length===1 && !roles.babysitter[0].provider", "roles.babysitter=[]", "[provider]||['low','medium','high']", "entries.push({provider:'',model:'',effort:'high'})"} {
		if !strings.Contains(js, text) {
			t.Fatal(text)
		}
	}
	for _, text := range []string{"babysitter:'방향 감독", "name==='babysitter'?'끄기':'모델 선택'", "[{provider:'',model:'',effort:'high'}]"} {
		if !strings.Contains(views, text) {
			t.Fatal(text)
		}
	}
}
