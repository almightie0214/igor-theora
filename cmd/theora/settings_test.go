package main_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestConsoleRolesApplyToNextRunAndLogout(t *testing.T) {
	c := newTaskCLI(t)
	id := c.add()
	c.fakeProvider("new-model")
	api := startHomeConsole(t, c.home)
	path := "/api/settings/roles"
	var doc struct {
		Roles map[string][]map[string]string
	}
	if err := json.Unmarshal([]byte(api.check("GET", path, "", "", nil, 200)), &doc); err != nil {
		t.Fatal(err)
	}
	doc.Roles["orchestrator"][0]["model"] = "new-model"
	body, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	api.check("PUT", path, string(body), "", nil, 200)
	c.fails("blocked", "run", id)
	checkAccount := func(logged bool, key string) {
		t.Helper()
		var rows []struct {
			Provider, Account string
			LoggedIn          bool `json:"logged_in"`
		}
		raw := api.check("GET", "/api/accounts", "", "", nil, 200)
		if err := json.Unmarshal([]byte(raw), &rows); err != nil || len(rows) != 1 || rows[0].Provider != "codex" || rows[0].Account != key || rows[0].LoggedIn != logged {
			t.Fatalf("계정 %s (%v)", raw, err)
		}
	}
	checkAccount(true, "codex")
	api.check("DELETE", "/api/accounts/codex", "", "", nil, 200)
	checkAccount(false, "")
	c.count(0, "SELECT count(*) FROM accounts")
	if got := c.command("status"); !strings.Contains(got, "codex: 로그인 없음 · theora login codex") {
		t.Fatal(got)
	}
}

func TestLogoutAndStatusWithoutDB(t *testing.T) {
	c := newTaskCLI(t)
	c.fakeProvider("planner")
	if got := c.command("status"); !strings.Contains(got, "codex") {
		t.Fatal(got)
	}
	if got := c.command("logout", "codex"); strings.TrimSpace(got) != "codex 로그아웃함 · 다시 쓰려면 theora login codex" {
		t.Fatal(got)
	}
	c.fails("없는 계정: codex", "logout", "codex")
	if _, err := os.Stat(filepath.Join(c.home, "data", "theora.sqlite3")); !os.IsNotExist(err) {
		t.Fatalf("DB 생성 여부: %v", err)
	}
}

func TestConsoleUsageReport(t *testing.T) {
	c := newTaskCLI(t)
	id := c.add()
	api := startHomeConsole(t, c.home)
	conv, err := api.db.CreateConversation("repo2", "", c.home, "default", config.Target{}, store.HumanWord{Body: "대화 제목"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		task, conversation any
		role               string
		input, output      int
		cached             any
		at                 string
	}{
		{id, nil, "orchestrator", 60, 5, 20, "2026-12-01T00:00:00.100000000Z"},
		{id, nil, "reviewer", 10, 1, 3, "2026-12-02T00:00:00.000000000Z"},
		{nil, conv.ID, "assistant", 30, 4, nil, "2026-12-03T00:00:00.000000000Z"},
	} {
		_, err := c.db.Exec(`INSERT INTO usage(task_id,conversation_id,role,provider,model,account,input,cached_input,output,recorded_at)
			VALUES(?,?,?,'codex','planner','codex',?,?,?,?)`, row.task, row.conversation, row.role, row.input, row.cached, row.output, row.at)
		if err != nil {
			t.Fatal(err)
		}
	}
	type counts struct {
		Input, Output int
		Cached        *int `json:"cached_input"`
	}
	type row struct {
		counts
		ID, Kind, Title string
		Details         []counts
	}
	read := func(query string) (counts, []row) {
		t.Helper()
		var got struct {
			Total counts
			Rows  []row
		}
		if err := json.Unmarshal([]byte(api.check("GET", "/api/usage"+query, "", "", nil, 200)), &got); err != nil {
			t.Fatal(err)
		}
		return got.Total, got.Rows
	}
	total, rows := read("")
	want := []row{
		{counts{30, 4, nil}, conv.ID, "conversation", "대화 제목", []counts{{30, 4, nil}}},
		{counts{70, 6, new(23)}, id, "task", "original", []counts{{60, 5, new(20)}, {10, 1, new(3)}}},
	}
	if total != (counts{100, 10, nil}) || !reflect.DeepEqual(rows, want) {
		t.Fatalf("%+v %+v", total, rows)
	}
	total, rows = read("?since=2026-12-01T09:00:00.100000001%2B09:00")
	if total.Input != 40 || len(rows) != 2 {
		t.Fatal(total, rows)
	}
	api.check("GET", "/api/usage?since=어제", "", "", nil, 400)
}
