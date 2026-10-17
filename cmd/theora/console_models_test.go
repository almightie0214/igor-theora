package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

type consoleRolesSnapshot struct {
	Roles     map[string][]config.Role `json:"roles"`
	Inherited map[string]string        `json:"roles_inherited"`
	Revision  string                   `json:"revision"`
}

func TestConsoleSettingsRolesList(t *testing.T) {
	t.Parallel()
	dir, _, c, h := writeConsole(t)
	c.models = emptyConsoleModels
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	entry := `{"provider":"xai","model":"grok-4.7","effort":"high"}`
	writeTestFile(t, path, `{"roles":{"implementer":[`+entry+`],"reviewer":`+entry+`,"briefer":[`+entry+`],"designer":[`+entry+`]}}`)
	var settings consoleRolesSnapshot
	text := servedConsoleText(t, h, "/api/settings")
	if err := json.Unmarshal([]byte(text), &settings); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(settings.Inherited, map[string]string{"maestro": "implementer"}) {
		t.Fatal(settings.Inherited)
	}
	for _, name := range []string{"implementer", "reviewer", "maestro", "briefer"} {
		if len(settings.Roles[name]) != 1 || settings.Roles[name][0].Model != "grok-4.7" {
			t.Fatal(name, settings.Roles)
		}
	}
	checkConsoleRolesListSave(t, h, path, settings)
	checkRoleListAssets(t, h)
	if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &settings); err != nil {
		t.Fatal(err)
	}
	if len(settings.Roles["implementer"]) != 2 || settings.Roles["implementer"][1].Model != "gpt-6-luna" {
		t.Fatal(settings.Roles)
	}
	writeTestFile(t, path, `{"roles":{"implementer":[`+entry+`],"reviewer":`+entry+`,"designer":`+entry+`}}`)
	if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &settings); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(settings.Inherited, map[string]string{"maestro": "implementer", "briefer": "maestro"}) {
		t.Fatal(settings.Inherited)
	}
}

func checkConsoleRolesListSave(t *testing.T, h http.Handler, path string, settings consoleRolesSnapshot) {
	settings.Roles["implementer"] = append(settings.Roles["implementer"], config.Role{Provider: "codex", Model: "gpt-6-luna", Effort: "high", ServiceTier: "default", ContextTokens: 872000})
	settings.Roles["maestro"] = settings.Roles["implementer"]
	body, _ := json.Marshal(consoleRow{"revision": settings.Revision, "roles": settings.Roles})
	if r := consolePost(h, "/settings/roles", string(body)); r.Code != 200 {
		t.Fatal(r.Code, r.Body)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var saved struct {
		Roles map[string]json.RawMessage `json:"roles"`
	}
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Roles["maestro"] != nil || saved.Roles["implementer"][0] != '[' || saved.Roles["reviewer"][0] != '{' {
		t.Fatal(string(raw))
	}
	if r := consolePost(h, "/settings/roles", string(body)); r.Code != 409 {
		t.Fatal(r.Code, r.Body)
	}
}

func TestConsoleRolesListInvalid(t *testing.T) {
	t.Parallel()
	dir, _, c, h := writeConsole(t)
	c.models = emptyConsoleModels
	settings, err := consoleSettings(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	before, _ := os.ReadFile(path)
	entries := settings["roles"].(map[string][]config.Role)
	for _, invalid := range []string{`{}`, `[]`, `[{"provider":"codex","model":"m"}]`, `[{"provider":"codex","model":"m","effort":"high"},{"provider":"codex","model":"m","effort":"low"}]`, `[{"provider":"claude","model":"m","effort":"high","service_tier":"priority"}]`, `[[{"provider":"codex","model":"m","effort":"high"}]]`} {
		fields := map[string]json.RawMessage{}
		for name, list := range entries {
			fields[name], _ = json.Marshal(list)
		}
		fields["implementer"] = json.RawMessage(invalid)
		body, _ := json.Marshal(consoleRow{"revision": settings["revision"], "roles": fields})
		if r := consolePost(h, "/settings/roles", string(body)); r.Code != 400 {
			t.Fatalf("%s: %d %s", invalid, r.Code, r.Body)
		}
		after, _ := os.ReadFile(path)
		if !bytes.Equal(before, after) {
			t.Fatal("invalid roles changed file")
		}
	}
}

func checkRoleListAssets(t *testing.T, h http.Handler) {
	views := servedConsoleText(t, h, "/static/views.js")
	requireConsoleText(t, views, "roleEntry(name,r,i,roles[name].length", "모델 추가", "move('위로','up'", "move('아래로','down'", "count>1?", `class="menu-danger" data-move="delete">삭제</button>`, "roles_inherited", "설정을 따름", `data-model="${esc(value)}"`, "modelMenu(name,value,models,shown,configured,index,count)")
	script := servedConsoleText(t, h, "/static/console.js")
	requireConsoleText(t, script, "roles[card.dataset.role]=[...card.querySelectorAll('.role-entry')].map", "entries.push({provider:'',model:'',effort:'high'})", "entries.splice(index,1)", "[entries[index],entries[next]]=[entries[next],entries[index]]", "if(kind==='roles')return {roles:readRoles()}", "'/settings/'+kind", "await post(path,", "roleBadges()", "autosave('roles')", "if(parent && card?.dataset.edited!=='true')roles[name]=roles[parent].map")
}

func TestConsoleRoleEntryState(t *testing.T) {
	t.Parallel()
	dir, _, c, h := writeConsole(t)
	c.models = emptyConsoleModels
	for _, key := range []string{"codex", "codex-2", "claude", "claude-2", "xai"} {
		provider := strings.Split(key, "-")[0]
		_, n, ok := accountNumberFromKey(provider, key)
		if !ok {
			t.Fatal(key)
		}
		writeTestFile(t, filepath.Join(dir, ".theora", "config", accountFileName(provider, n, ".json")), `{}`)
	}
	state := accountsState{Accounts: map[string]accountState{
		"codex": {State: "exhausted", Until: "2099-10-08T02:00:00Z"}, "codex-2": {State: "exhausted", Until: "2099-10-08T01:00:00Z"},
		"claude": {State: "rejected"}, "claude-2": {State: "rejected"}, "xai": {State: "active"},
	}}
	if err := writeAccountState(filepath.Join(dir, ".theora", "data", "accounts.state"), state); err != nil {
		t.Fatal(err)
	}
	checkRoleEntryRows(t, h, state)
	views := servedConsoleText(t, h, "/static/views.js")
	requireConsoleText(t, views, "a.provider===provider && a.connected", "if(!rows.length)return ''", "rows.every(a=>a.state==='rejected')", "거부됨", "rows.every(a=>a.state==='exhausted' && Date.parse(a.until)>now)", "Date.parse(a.until)<Date.parse(first)?a.until:first", "한도 소진 ·", "return '';", "roleEntryBadge(accounts,r.provider)")
}

func checkRoleEntryRows(t *testing.T, h http.Handler, state accountsState) {
	for _, path := range []string{"/api/settings", "/api/quotas"} {
		var rows []consoleRow
		raw := servedConsoleText(t, h, path)
		if path == "/api/settings" {
			var value struct {
				Accounts []consoleRow `json:"accounts"`
			}
			if err := json.Unmarshal([]byte(raw), &value); err != nil {
				t.Fatal(err)
			}
			rows = value.Accounts
		} else if err := json.Unmarshal([]byte(raw), &rows); err != nil {
			t.Fatal(err)
		}
		if len(rows) != 5 {
			t.Fatal(path, rows)
		}
		for _, row := range rows {
			wanted := state.Accounts[row["key"].(string)]
			if row["state"] != wanted.State || row["until"] != wanted.Until {
				t.Fatal(row, wanted)
			}
		}
	}
}

func TestConsoleUsageByModel(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	seedTask(t, s)
	id := seedRun(t, s, "implement", 1)
	ctx := context.Background()
	at := time.Date(2026, 10, 8, 0, 0, 0, 0, time.UTC)
	for _, event := range []store.Event{
		{Kind: "model_response", Payload: `{"Provider":"codex","Model":"m","Account":"codex","Usage":{"Input":20,"CachedInput":5,"Output":2},"Tried":[{"Provider":"xai","Model":"n","Usage":{"Input":10,"CachedInput":3,"Output":1}}]}`},
		{Kind: "note", Payload: `{"provider_tried":[{"Provider":"xai","Model":"n","Usage":{"Input":7,"Output":2}}]}`},
		{Kind: "model_response", Payload: `{"Usage":{"Input":4,"Output":1}}`},
		{Kind: "model_response", Payload: `{"Provider":"codex","Model":"m","Account":"codex","Usage":{"Input":1,"Output":1},"Tried":null}`},
	} {
		if err := s.AppendEvent(ctx, id, event.Kind, event.Payload, at); err != nil {
			t.Fatal(err)
		}
	}
	var data struct {
		Rows  []consoleRow `json:"rows"`
		Total consoleRow   `json:"total"`
	}
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/usage?by=model")), &data); err != nil {
		t.Fatal(err)
	}
	want := consoleRow{"id": "", "responses": float64(4), "uncached": float64(34), "input": float64(42), "cached": float64(8), "output": float64(7)}
	if !reflect.DeepEqual(data.Total, want) || len(data.Rows) != 3 {
		t.Fatal(data)
	}
	for _, row := range data.Rows {
		if _, ok := row["runs"]; ok {
			t.Fatal(row)
		}
		if row["id"] == "기록 전" && (row["responses"] != float64(0) || row["uncached"] != float64(4)) {
			t.Fatal(row)
		}
		if row["id"] == "xai/n" && row["responses"] != float64(2) {
			t.Fatal(row)
		}
	}
	script, _ := consoleFiles.ReadFile("console/console.js")
	views, _ := consoleFiles.ReadFile("console/views.js")
	requireConsoleText(t, string(script), "['model','모델별']", "'/api/usage?by='")
	requireConsoleText(t, string(views), "'responses' in data.total", "model?r.responses:r.runs", "응답 수")
}

func TestConsoleLogShowsResponseModel(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	seedTask(t, s)
	id := seedRun(t, s, "implement", 1)
	payload := `{"Provider":"codex","Model":"m","Account":"codex-2","Usage":{"Input":9,"Output":1}}`
	if err := s.AppendEvent(context.Background(), id, "model_response", payload, time.Date(2026, 10, 8, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if text := consoleGet(t, s, dir, "/api/log/g/t"); !strings.Contains(text, `"model":"codex/m@codex-2"`) || !strings.Contains(text, `"usage":"9 (캐시 0%) · 출력 1"`) || !strings.Contains(text, `"text":""`) || !strings.Contains(text, `"open":true`) {
		t.Fatal(text)
	}
	var out bytes.Buffer
	if _, err := logOutput(context.Background(), s, arguments{values: []string{"g/t"}}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "model_response codex/m@codex-2 ") {
		t.Fatal(out.String())
	}
	for _, text := range []string{`{}`, `{"Model":"m"}`, `{"Provider":"codex","Model":"m"}`, `invalid`} {
		if prefix := responseTargetPrefix(store.Event{Kind: "model_response", Payload: text}); prefix != "" {
			t.Fatal(prefix)
		}
	}
	out.Reset()
	if _, err := logOutput(context.Background(), s, arguments{values: []string{"g/t"}, raw: true}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(out.String(), payload+"\n") || strings.Contains(out.String(), "codex/m@codex-2") {
		t.Fatal(out.String())
	}
}
