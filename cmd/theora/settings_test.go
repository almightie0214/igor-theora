package main_test

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	cli "github.com/almightie0214/igor-theora/cmd/theora"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestConsoleRolesApplyToNextRunAndLogout(t *testing.T) {
	t.Parallel()
	c := newTaskCLI(t)
	id := c.add()
	c.fakeProvider("new-model")
	api := startHomeConsole(t, c.home, c.profile)
	path := "/api/settings/roles"
	var doc struct {
		Roles map[string][]map[string]string
	}
	if err := json.Unmarshal([]byte(api.check("GET", path, "", "", nil, 200)), &doc); err != nil {
		t.Fatal(err)
	}
	api.cliRoleErrors(path)
	// Settings the console does not edit survive its save.
	config := filepath.Join(c.home, "config", "theora.json")
	raw, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	const unknown = `"unknown": { "threshold": 9007199254740993, "text": "<keep>" }`
	writeFile(t, config, "{"+unknown+`,"no_progress_minutes":23,`+string(raw[1:]))
	doc.Roles["orchestrator"][0]["model"] = "new-model"
	body, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	api.check("PUT", path, string(body), "", nil, 200)
	saved, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"threshold": 9007199254740993`, `"<keep>"`, `"no_progress_minutes": 23`, `"new-model"`} {
		if !strings.Contains(string(saved), want) {
			t.Fatalf("%s missing from saved settings %s", want, saved)
		}
	}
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
	// With no account left the run says so instead of reporting blocked accounts.
	if err := cli.Command(t.Context(), []string{"run", id}, c.home, c.profile, c.client, io.Discard); err == nil || !strings.Contains(err.Error(), "not logged in") || strings.Contains(err.Error(), "blocked") {
		t.Fatal(err)
	}
}

// D36: a role table the console refuses, with the reason a person reads.
func (c *consoleTest) cliRoleErrors(path string) {
	t := c.t
	t.Helper()
	const one = `[{"provider":"codex","model":"m","effort":"high"}]`
	table := func(orchestrator, implementer, reviewer, more string) string {
		return fmt.Sprintf(`{"roles":{"orchestrator":%s,"implementer":%s,"reviewer":%s%s}}`, orchestrator, implementer, reviewer, more)
	}
	for _, tc := range []struct{ roles, want string }{
		{table("[]", one, one, ""), "roles.orchestrator: 첫 번째 대상이 필요합니다"},
		{table(one, one, one, `,"assistant":[{"provider":"codex","model":"m","effort":"high"},{"provider":"codex","model":"n","effort":"high"}]`),
			"roles.assistant: 대화 도우미는 대상 하나만 둡니다. 대상 2개 중 쓸 하나만 남기세요"},
		{table(`[{"provider":"codex","model":"m","effort":"high","context_window":7000}]`, `[{"provider":"codex","model":"m","effort":"high","context_window":9000}]`, one, ""),
			"roles.implementer: 1번째 대상: codex/m의 context_window가 다른 역할(7000)과 다릅니다"},
		{table(one, `[{"provider":"codex","model":"m","effort":"high"},{"provider":"codex","model":"m","effort":"low"}]`, one, ""), "roles.implementer: 2번째 대상: 중복 대상 codex/m"},
		{table(one, one, `[{"provider":"agy","model":"m","effort":"high"}]`, ""), `roles.reviewer: 1번째 대상: 알 수 없는 provider "agy"`},
		{table(one, one, `[{"provider":"claude","model":"m"}]`, ""), "roles.reviewer: 1번째 대상: model과 effort가 필요합니다"},
		{table(one, one, `[{"provider":"claude","model":"m","effort":"high","service_tier":"priority"}]`, ""), "roles.reviewer: 1번째 대상: service_tier는 codex만 설정할 수 있습니다"},
	} {
		var got struct{ Error string }
		body := c.check("PUT", path, tc.roles, "", nil, 400)
		if err := json.Unmarshal([]byte(body), &got); err != nil || got.Error != tc.want {
			t.Fatalf("%s: %s, want %s", tc.roles, body, tc.want)
		}
	}
}

func TestLogoutAndStatusWithoutDB(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
	c := newTaskCLI(t)
	id := c.add()
	api := startHomeConsole(t, c.home, c.profile)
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
		NewInput int `json:"new_input"`
		Output   int
		Cached   int `json:"cached_input"`
		Unknown  int `json:"cache_unknown"`
	}
	type entry struct{ Usage counts }
	type row struct {
		entry
		ID, Kind, Title string
		Details         []entry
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
		{entry{counts{30, 4, 0, 1}}, conv.ID, "conversation", "대화 제목", []entry{{counts{30, 4, 0, 1}}}},
		{entry{counts{47, 6, 23, 0}}, id, "task", "original", []entry{{counts{40, 5, 20, 0}}, {counts{7, 1, 3, 0}}}},
	}
	if total != (counts{77, 10, 23, 1}) || !reflect.DeepEqual(rows, want) {
		t.Fatalf("%+v %+v", total, rows)
	}
	total, rows = read("?since=2026-12-01T09:00:00.100000001%2B09:00")
	if total.NewInput != 37 || len(rows) != 2 {
		t.Fatal(total, rows)
	}
	api.check("GET", "/api/usage?since=어제", "", "", nil, 400)
	// More owners than the report lists: the total still counts all, and a title shows its first line.
	_, err = c.db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<201)
		INSERT INTO tasks(id,repo,base,spec,status) SELECT 'B-'||i,'repo','main',json_object('outcome',?),'waiting' FROM n`, "한 줄\r\n본문")
	if err == nil {
		_, err = c.db.Exec(`INSERT INTO usage(task_id,role,provider,model,account,input,cached_input,output,recorded_at)
			SELECT id,'reviewer','codex','planner','codex',3,2,1,'2026-12-04T00:00:00.'||printf('%09d',rowid)||'Z' FROM tasks WHERE id LIKE 'B-%'`)
	}
	if err != nil {
		t.Fatal(err)
	}
	total, rows = read("")
	if len(rows) != 200 || total.NewInput != 77+201 || total.Output != 10+201 || rows[0].Title != "한 줄" || rows[0].ID != "B-201" {
		t.Fatalf("%+v %d rows, first %+v", total, len(rows), rows[0])
	}
}
