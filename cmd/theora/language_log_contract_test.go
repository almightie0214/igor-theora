package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/briefer"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestLanguageLog(t *testing.T) {
	testHome(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if err := lang.Save(home, "en"); err != nil {
		t.Fatal(err)
	}
	t.Run("log response and detail", checkLanguageLogAPI)
	t.Run("usage and account names", func(t *testing.T) { checkLanguageLogUsage(t, home) })
	t.Run("briefer output", checkLanguageLogBriefer)
	t.Run("key account names", checkLanguageLogAccount)
	t.Run("quota storage and display", func(t *testing.T) { checkLanguageLogQuota(t, home) })
	t.Run("parsed headers", checkLanguageLogHeaders)
}

func logNoKorean(t *testing.T, text string) {
	for _, r := range text {
		if r >= '가' && r <= '힣' {
			t.Fatalf("untranslated platform text: %s", text)
		}
	}
}

func checkLanguageLogAPI(t *testing.T) {
	testHome(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	designOK(t, lang.Save(home, "en"))
	dir, s := projectStore(t)
	seedTask(t, s)
	id := seedRun(t, s, "implement", 1)
	cases := []struct{ kind, payload string }{
		{"model_request", `{"Model":"m","Keep":1,"Append":[{"response":0,"index":1}]}`},
		{"model_response", `{"Provider":"codex","Model":"m","Usage":{"Input":10,"CachedInput":5,"Output":2},"Cache":{"PrevInput":10}}`},
		{"model_response", `{"Usage":{"Input":1,"Output":2}}`},
		{"model_request", `{"Refresh":true}`},
		{"model_response", `{"Refresh":true}`},
		{"tool_call", `{"name":"write_file","arguments":{"path":"a","content":"one\ntwo"}}`},
		{"tool_call", `{"name":"edit_file","arguments":{"path":"a","old":"one","new":"two"}}`},
		{"tool_call", `{"name":"submit_review","arguments":{"verdict":"pass","summary":"OK"}}`},
		{"tool_call", `{"name":"submit_review","arguments":{"verdict":"changes_requested","findings":[{"severity":"blocking"}]}}`},
		{"tool_result", `{"output":"one\ntwo"}`},
		{"tool_result", `{"output":"one\n[exit 0]"}`},
		{"tool_result", `{"output":"tool_error: missing","items":2,"failed":1}`},
		{"tool_result", `{"Argv":["go","test"],"ExitCode":1}`},
		{"note", `{"operator_action":{"action":"update_goal","changed":{"task":{"deps":["g/p"]}},"before":{}}}`},
		{"note", `{"operator_action":{"action":"update_goal","by":"maestro","changed":{"task":{"title":"x"}},"before":{}}}`},
		{"note", `{"line_grant":{"by":"maestro","over":{"sqlite_tables":1}}}`},
		{"note", `{"maestro":"limit reached"}`},
	}
	for _, tc := range cases {
		if err := s.AppendEvent(t.Context(), id, tc.kind, tc.payload, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
			t.Fatal(err)
		}
	}
	var rows []struct{ Events []consoleRow }
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/log/g/t")), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || len(rows[0].Events) != len(cases) {
		t.Fatal(rows)
	}
	for i, event := range rows[0].Events {
		if i == 12 {
			if event["label"] != "실패" || event["tone"] != "error" {
				t.Fatal("failure signal changed", event)
			}
			event["label"] = ""
		}
		data, err := json.Marshal(event)
		if err != nil {
			t.Fatal(err)
		}
		logNoKorean(t, string(data))
		logNoKorean(t, consoleGet(t, s, dir, fmt.Sprintf("/api/log/g/t?event=%.0f", event["seq"])))
	}
	logScreenRoleLog(t, home, s, dir, rows[0].Events)
	user := "사람과 agent의 글"
	if got := consoleResponseDetail(`{"Items":[{"type":"message","content":[{"text":"` + user + `"}]}]}`); got != user {
		t.Fatal("authored content changed", got)
	}
	payload, _ := json.Marshal(map[string]string{"output": strings.Repeat("x", 200001)})
	logNoKorean(t, consoleEventDetail(store.Event{Kind: "tool_result", Payload: string(payload)}))
}

func logScreenRoleLog(t *testing.T, home string, s *store.Store, dir string, events []consoleRow) {
	if events[13]["more"] != true || !strings.Contains(fmt.Sprint(events[14]["text"]), "Maestro:") || !strings.Contains(fmt.Sprint(events[15]["text"]), "Maestro:") || events[16]["text"] != "Limit reached" {
		t.Fatal("screen role summary missing", events[14:])
	}
	designOK(t, lang.Save(home, "ko"))
	korean := consoleGet(t, s, dir, "/api/log/g/t")
	for _, want := range []string{"\"text\":\"조율자: \"", "조율자: sqlite_tables +1", "\"label\":\"조율자\"", "\"text\":\"한도 도달\""} {
		if !strings.Contains(korean, want) {
			t.Fatal("Korean log summary missing", want, korean)
		}
	}
	designOK(t, lang.Save(home, "en"))
}

func checkLanguageLogUsage(t *testing.T, home string) {
	dir, s := projectStore(t)
	seedTask(t, s)
	id := seedRun(t, s, "implement", 1)
	if err := s.AppendEvent(t.Context(), id, "model_response", `{"Usage":{"Input":11}}`, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	text := consoleGet(t, s, dir, "/api/usage?by=model")
	logNoKorean(t, text)
	if !strings.Contains(text, `"input":11`) || !strings.Contains(text, "Not recorded") {
		t.Fatal(text)
	}
	if err := lang.Save(home, "ko"); err != nil {
		t.Fatal(err)
	}
	if text := consoleGet(t, s, dir, "/api/usage?by=model"); !strings.Contains(text, "기록 전") || !strings.Contains(text, `"input":11`) {
		t.Fatal("translated read changed stored usage", text)
	}
	if err := lang.Save(home, "en"); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, settingsFileIn("typesafe-auth.json"), `{"api_key":"language-test-key"}`)
	judge := &config.Judge{Provider: "typesafe", Model: "jev-preview"}
	view, err := judgeView(t.Context(), s, judge, dir, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil || view == nil || view["status"] != "정상" {
		t.Fatal(view, err)
	}
	var out bytes.Buffer
	if err := judgeUsageOutput(&out, view); err != nil {
		t.Fatal(err)
	}
	logNoKorean(t, out.String())
}

func checkLanguageLogQuota(t *testing.T, home string) {
	_, s := projectStore(t)
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	opts := providerOptions("claude", &codex.Auth{Provider: "claude"})
	body := []byte(`{"limits":[{"kind":"weekly_all","percent":20},{"kind":"weekly_scoped","percent":30,"scope":{"model":{"display_name":"claude-opus-x"}}},{"kind":"weekly_scoped","percent":40}]}`)
	for _, code := range []string{"ko", "en"} {
		if err := lang.Save(home, code); err != nil {
			t.Fatal(err)
		}
		q, err := opts.Quota(body)
		if err != nil || len(q.Windows) != 3 {
			t.Fatal(q, err)
		}
		for i, want := range []string{"1주", "1주 · claude-opus-x", "1주 · 모델"} {
			if q.Windows[i].Label != want {
				t.Fatal("quota key translated", q)
			}
		}
		if _, err := s.MergeQuota(t.Context(), "claude", storedQuota(q), at); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := s.Quotas(t.Context())
	if err != nil || len(rows) != 1 || len(rows[0].Windows) != 3 || rows[0].Windows[2].Label != "1주 · 모델" {
		t.Fatal("language changed stored merge keys", rows, err)
	}
	for _, tc := range []struct{ raw, want string }{
		{"1주 · claude-opus-x", "1 week · claude-opus-x"},
		{"1주 · 모델", "1 week · Model"},
		{"요청", "Requests"}, {"토큰", "Tokens"},
		{"5h", "5h"}, {"unknown · custom-model", "unknown · custom-model"},
	} {
		if got := quotaLabelText(tc.raw); got != tc.want {
			t.Fatalf("%q: got %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func checkLanguageLogHeaders(t *testing.T) {
	testHome(t)
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	rows := consoleLogRows([]store.TaskLogRun{
		{Run: store.Run{ID: 1, Stage: "merge", Status: "running", Attempt: 1, Round: 1}},
		{Run: store.Run{ID: 2, Stage: "gate", Status: "running", Attempt: 1, Round: 1, Worktree: filepath.Join("worktrees", "integration")}},
	}, at)
	if len(rows) != 1 || !strings.HasSuffix(rows[0]["header"].(string), " · 병합 tree gate 중") {
		t.Fatal(rows)
	}
	gate := rows[0]["gates"].([]consoleRow)[0]
	if gate["header"] != "병합 tree gate · run 2 [running]" {
		t.Fatal(gate)
	}
	progress := gateProgressLabel(store.Run{Stage: "gate", Status: "running", Progress: `{"Step":1,"Steps":2,"Command":"go test","At":"2026-01-01T00:00:00Z","Packages":2,"Done":1,"Failed":1,"Next":"pkg"}`}, at.Add(61*time.Second))
	logNoKorean(t, progress)
}

func checkLanguageLogBriefer(t *testing.T) {
	testHome(t)
	for _, event := range []store.Event{
		{Kind: "model_request", Payload: `{"Items":[{}]}`},
		{Kind: "model_response", Payload: `{}`},
		{Kind: "tool_result", Payload: `{"output":"hello"}`},
		{Kind: "tool_result", Payload: `{"Argv":["go","test"],"ExitCode":0}`},
	} {
		label, text := briefer.EventSummary(event)
		logNoKorean(t, label+text)
	}
	_, s := projectStore(t)
	seedTask(t, s)
	seedRun(t, s, "implement", 1)
	actions := briefer.Actions{Ctx: t.Context(), Store: s, ID: 1, Wake: func() {}}
	for _, want := range []string{"Delivered", "Already delivered"} {
		got, err := actions.Tell("g/t", "human instruction")
		if err != nil || got != want {
			t.Fatal(got, err)
		}
	}
}

func checkLanguageLogAccount(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	writeTestFile(t, settingsFileIn("coral-auth.json"), `{"provider":"coral","api_key":"language-test-key-1234"}`)
	var quotas []consoleRow
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/quotas")), &quotas); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, row := range quotas {
		if row["provider"] == "coral" && row["connected"] == true {
			found = true
			logNoKorean(t, row["name"].(string))
			if row["name"] != "API key …1234" {
				t.Fatal(row)
			}
		}
	}
	if !found {
		t.Fatal("key account missing", quotas)
	}
}
