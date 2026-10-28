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
	t.Run("usage", checkEventSummaryUsage)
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
	for _, tc := range []struct{ payload, usage, title string }{
		{`{"Usage":{"Input":26000,"CachedInput":8676,"Output":30},"Cache":{"PrevInput":8700}}`, "26k (재사용 100%) · 출력 30", "입력 26,000 · 캐시 읽기 8,676 · 직전 입력 8,700 · 출력 30"},
		{`{"Usage":{"Input":26000,"CachedInput":1000,"Output":30},"Cache":{"PrevInput":8700}}`, "26k (재사용 11%) · 출력 30", "입력 26,000 · 캐시 읽기 1,000 · 직전 입력 8,700 · 출력 30"},
		{`{"Usage":{"Input":26000,"CachedInput":9000,"Output":30},"Cache":{"PrevInput":8700}}`, "26k (재사용 100%) · 출력 30", "입력 26,000 · 캐시 읽기 9,000 · 직전 입력 8,700 · 출력 30"},
		{`{"Usage":{"Input":26000,"CachedInput":8676,"Output":30},"Cache":{}}`, "26k · 출력 30", "입력 26,000 · 캐시 읽기 8,676 · 출력 30"},
		{`{"Usage":{"Input":26000,"CachedInput":8676,"Output":30}}`, "26k · 출력 30", "입력 26,000 · 캐시 읽기 8,676 · 출력 30"},
	} {
		row := consoleEvent(store.Event{Kind: "model_response", Payload: tc.payload})
		if row["usage"] != tc.usage || row["usage_title"] != tc.title {
			t.Fatal(tc.payload, row)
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
