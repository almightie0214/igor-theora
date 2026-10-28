package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestEventSummary(t *testing.T) {
	testHome(t)
	t.Run("commands", checkEventSummaryCommands)
	t.Run("command inputs", checkEventSummaryInputs)
	t.Run("notes", checkEventSummaryNotes)
}

func checkEventSummaryCommands(t *testing.T) {
	dir, s := projectStore(t)
	seedTask(t, s)
	id := seedRun(t, s, "implement", 1)
	result := gate.CommandResult{Argv: []string{"go", "test", "./..."}, Stdout: []byte("first output line\nsecond output line\n"), Stderr: []byte("private error output\n")}
	for _, tc := range []struct {
		exit              int
		duration          time.Duration
		label, text, tone string
	}{
		{0, 123*time.Second + 400*time.Millisecond, "결과", "go test ./... · exit 0 · 2m3s", "ok"},
		{1, 123 * time.Second, "실패", "go test ./... · exit 1 · 2m3s", "error"},
		{0, 0, "결과", "go test ./... · exit 0", "ok"},
	} {
		result.ExitCode, result.Duration = tc.exit, tc.duration
		payload, err := json.Marshal(result)
		designOK(t, err)
		designOK(t, s.AppendEvent(t.Context(), id, "tool_result", string(payload), time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)))
		var runs []struct {
			Events []struct {
				Seq               int64
				Label, Text, Tone string
				More              bool
			}
		}
		designOK(t, json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/log/g/t")), &runs))
		if len(runs) != 1 || len(runs[0].Events) == 0 {
			t.Fatal(runs)
		}
		row := runs[0].Events[len(runs[0].Events)-1]
		if row.Label != tc.label || row.Text != tc.text || row.Tone != tc.tone || !row.More {
			t.Fatal(row)
		}
		var detail struct {
			Seq        int64
			Kind, Text string
		}
		designOK(t, json.Unmarshal([]byte(consoleGet(t, s, dir, fmt.Sprintf("/api/log/g/t?event=%d", row.Seq))), &detail))
		if detail.Seq != row.Seq || detail.Kind != "tool_result" || !strings.Contains(detail.Text, "stdout:\n"+string(result.Stdout)) || !strings.Contains(detail.Text, "stderr:\n"+string(result.Stderr)) {
			t.Fatal("summary lost original output link", detail)
		}
	}
}

func checkEventSummaryInputs(t *testing.T) {
	for _, tc := range []struct{ payload, label, text string }{
		{`{"Argv":["go","test","./..."],"ExitCode":0,"Duration":1600000000,"Stdout":"c2VjcmV0","Stderr":"private"}`, "결과", "go test ./... · exit 0 · 2s"},
		{`{"Argv":["go","vet"],"ExitCode":2,"Duration":0}`, "실패", "go vet · exit 2"},
		{`{"Argv":["false"],"ExitCode":-1,"Duration":-1000000000}`, "실패", "false · exit -1"},
		{`{"Argv":[],"ExitCode":0,"Duration":1}`, "결과", " · exit 0 · 0s"},
		{`{"Argv":["echo"],"ExitCode":0}`, "결과", "echo · exit 0"},
		{`{"Argv":["go"],"ExitCode":0,"Duration":"slow"}`, "결과", "go · exit 0"},
	} {
		row := consoleEvent(store.Event{Kind: "tool_result", Payload: tc.payload})
		if row["label"] != tc.label || row["text"] != tc.text {
			t.Fatal(tc.payload, row)
		}
	}
	for _, payload := range []string{
		`{`, `null`, `{"Argv":["go"]}`, `{"ExitCode":0}`,
		`{"Argv":null,"ExitCode":0}`, `{"Argv":[null],"ExitCode":0}`,
		`{"Argv":[1],"ExitCode":0}`, `{"Argv":"go test","ExitCode":0}`,
		`{"Argv":["go"],"ExitCode":null}`, `{"Argv":["go"],"ExitCode":"0"}`,
		`{"Argv":["go"],"ExitCode":0.5}`, `{"result":{"Argv":["go"],"ExitCode":0}}`,
	} {
		row := consoleEvent(store.Event{Kind: "tool_result", Payload: payload})
		if row["label"] != "결과" || row["text"] != payload {
			t.Fatal("invalid command promoted", payload, row)
		}
	}
	payload, err := json.Marshal(map[string]any{"Argv": []string{strings.Repeat("한😀", 100)}, "ExitCode": 1})
	designOK(t, err)
	row := consoleEvent(store.Event{Kind: "tool_result", Payload: string(payload)})
	text := row["text"].(string)
	if row["label"] != "실패" || !utf8.ValidString(text) || utf8.RuneCountInString(text) > 160 || !strings.HasSuffix(text, "…") {
		t.Fatal(row)
	}
}

func checkEventSummaryUsage(t *testing.T) {
	dir, s := projectStore(t)
	seedTask(t, s)
	id := seedRun(t, s, "implement", 1)
	chatID, err := s.StartRun(t.Context(), store.Run{GoalID: "theora-designer", TaskID: "designer", Stage: "design", StartedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)})
	designOK(t, err)
	cases := []struct{ payload, usage, title string }{
		{`{"Usage":{"Input":26000,"CachedInput":8676,"Output":30,"Known":{"Input":true,"CachedInput":true,"Output":true}},"Cache":{"PrevInput":8700,"PrevInputKnown":true}}`, "입력 26k · 히트 33.4% · 재사용 100% · 출력 30", "입력 26,000 · 캐시 읽기 8,676 · 직전 입력 8,700 · 출력 30"},
		{`{"Usage":{"Input":26000,"Output":30,"Known":{"Input":true,"Output":true}},"Cache":{"PrevInput":8700,"PrevInputKnown":true}}`, "입력 26k · 히트 — · 재사용 — · 출력 30", "캐시 읽기 0 (미제공)"},
		{`{"Usage":{"Input":26000,"CachedInput":0,"Output":30,"Known":{"Input":true,"CachedInput":true,"Output":true}},"Cache":{"PrevInput":8700,"PrevInputKnown":true}}`, "입력 26k · 히트 0.0% · 재사용 0% · 출력 30", "캐시 읽기 0 · 직전 입력 8,700"},
		{`{"Usage":{"Input":26000,"CachedInput":0,"Output":30},"Cache":{"PrevInput":8700}}`, "입력 — · 히트 — · 재사용 — · 출력 —", "캐시 읽기 0 (제공 여부 미확인)"},
		{`{"Usage":{"Input":26000,"CachedInput":8676,"Output":30,"Known":{"Input":true,"CachedInput":true,"Output":true}},"Cache":{"PrevInput":8700}}`, "입력 26k · 히트 33.4% · 재사용 — · 출력 30", "직전 입력 8,700 (제공 여부 미확인)"},
		{`{"Usage":{"Input":100,"CachedInput":101,"Known":{"Input":true,"CachedInput":true}},"Cache":{"PrevInput":100,"PrevInputKnown":true}}`, "입력 100 · 히트 — · 재사용 — · 출력 —", "히트: 자료 이상"},
		{`{"Refresh":true,"Usage":{"Input":100,"CachedInput":100,"Known":{"Input":true,"CachedInput":true}},"Cache":{"PrevInput":100,"PrevInputKnown":true}}`, "입력 100 · 히트 100.0% · 재사용 — · 출력 —", "재사용: 비교 대상 아님"},
		{`{"Usage":{"Input":100,"CachedInput":"bad","Known":{"Input":true,"CachedInput":true}}}`, "—", "자료 이상"},
		{`{"Usage":{"Input":100,"CachedInput":50,"Known":{"Input":true,"CachedInput":true}},"Cache":{"PrevInput":1.5,"PrevInputKnown":true}}`, "—", "자료 이상"},
		{`{"Usage":{"Input":0,"CachedInput":0,"Output":0,"Known":{"Input":true,"CachedInput":true,"Output":true}},"Cache":{"PrevInput":0,"PrevInputKnown":true}}`, "입력 0 · 히트 — · 재사용 — · 출력 0", "히트: 분모 0"},
	}
	for _, tc := range append(cases, consoleUsagePresenceCases()...) {
		for _, run := range []int64{id, chatID} {
			designOK(t, s.AppendEvent(t.Context(), run, "model_response", tc.payload, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)))
		}
		row := consoleEvent(store.Event{Kind: "model_response", Payload: tc.payload})
		if row["usage"] != tc.usage || !strings.Contains(fmt.Sprint(row["usage_title"]), tc.title) {
			t.Fatal(tc.payload, row)
		}
		if tc.usage != "—" && (!strings.Contains(fmt.Sprint(row["usage_title"]), "캐시 읽기 / 전체 입력") || !strings.Contains(fmt.Sprint(row["usage_title"]), "캐시 읽기 / 직전 입력")) {
			t.Fatal("rate denominators missing", row)
		}
		for _, path := range []string{"/api/log/g/t", fmt.Sprintf("/api/log/theora-designer/designer?run=%d", chatID)} {
			var rows []struct{ Events []consoleRow }
			designOK(t, json.Unmarshal([]byte(consoleGet(t, s, dir, path)), &rows))
			last := rows[0].Events[len(rows[0].Events)-1]
			if last["usage"] != row["usage"] || last["usage_title"] != row["usage_title"] {
				t.Fatal("shared log differs", path, last, row)
			}
		}
	}
	checkCacheRatePush(t, s, dir, id)
}

func consoleUsagePresenceCases() []struct{ payload, usage, title string } {
	const payload = `{"Usage":{"Input":100,"CachedInput":0,"Output":0,"Known":{"Input":true,"CachedInput":true,"Output":true}},"Cache":{"PrevInput":50,"PrevInputKnown":true}}`
	var cases []struct{ payload, usage, title string }
	for _, field := range []struct{ name, value string }{{"Input", "100"}, {"CachedInput", "0"}, {"Output", "0"}, {"PrevInput", "50"}} {
		for _, replacement := range []string{"", `"` + field.name + `":null,`} {
			text := strings.Replace(payload, `"`+field.name+`":`+field.value+`,`, replacement, 1)
			cases = append(cases, struct{ payload, usage, title string }{text, "—", "자료 이상"})
		}
	}
	return cases
}

func checkCacheRatePush(t *testing.T, s *store.Store, dir string, id int64) {
	events, err := s.ScreenEvents(t.Context(), 0)
	designOK(t, err)
	runs, err := s.ScreenRuns(t.Context(), []int64{id})
	designOK(t, err)
	messages := screenLogs("p", screenView{}, screenView{runs: runs, events: events})
	raw, err := json.Marshal(messages[0].data.(consoleRow)["runs"])
	designOK(t, err)
	var push, api []struct{ Events []consoleRow }
	designOK(t, json.Unmarshal(raw, &push))
	designOK(t, json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/log/g/t")), &api))
	for i, event := range api[0].Events {
		if push[0].Events[i]["usage"] != event["usage"] || push[0].Events[i]["usage_title"] != event["usage_title"] {
			t.Fatal("SSE cache rates differ", push, api)
		}
	}
}

func checkEventSummaryNotes(t *testing.T) {
	for _, tc := range []struct{ payload, label, text string }{
		{`{"needs_input":{"question":"질문?","context":"context"}}`, "needs_input", "질문?"},
		{`{"operator_answer":{"Question":"질문?","Answer":"답","by":"human"}}`, "operator_answer", "답"},
		{`{"operator_answer":{"question":"질문?","answer":"답","by":"human"}}`, "operator_answer", "답"},
		{`{"operator_action":{"reason":"중단"}}`, "operator_action", "중단"},
		{`{"z":"last","a":"first"}`, "a", "first"},
		{`{"event":{"opaque":1}}`, "event", `{"opaque":1}`},
		{`not JSON`, "note", "not JSON"},
	} {
		row := consoleEvent(store.Event{Kind: "note", Payload: tc.payload})
		if row["label"] != tc.label || row["text"] != tc.text {
			t.Fatal(tc.payload, row)
		}
	}
}
