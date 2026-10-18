package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestConsoleLogModelFields(t *testing.T) {
	t.Parallel()
	row := consoleEvent(store.Event{Kind: "model_request", Payload: `{"Model":"m","Effort":"high"}`})
	if row["model"] != "m" || row["effort"] != "high" {
		t.Fatal(row)
	}
	row = consoleEvent(store.Event{Kind: "model_request", Payload: `{"Model":"m"}`})
	if _, exists := row["effort"]; exists {
		t.Fatal(row)
	}
	for _, tc := range []struct {
		payload, usage, title, message string
		calls                          int
	}{
		{`{"Usage":{"Input":81166,"CachedInput":80412,"Output":796},"Items":[{"type":"function_call"},{"type":"function_call"},{"type":"reasoning"}]}`, "81k (캐시 99%) · 출력 796", "입력 81,166 · 캐시 80,412 · 출력 796", "", 2},
		{`{"Usage":{"Input":9876,"CachedInput":0,"Output":12345},"Items":[{"type":"message","content":[{"text":"first\nsecond"}]},{"type":"function_call"}]}`, "9,876 (캐시 0%) · 출력 12,345", "입력 9,876 · 캐시 0 · 출력 12,345", "first", 1},
		{`{"Usage":{"Input":10500,"CachedInput":5250},"Items":[]}`, "11k (캐시 50%) · 출력 0", "입력 10,500 · 캐시 5,250 · 출력 0", "", 0},
		{`{}`, "0 (캐시 0%) · 출력 0", "입력 0 · 캐시 0 · 출력 0", "", 0},
		{fmt.Sprintf(`{"Items":[{"type":"message","content":[{"text":%q}]}]}`, strings.Repeat("😀", 161)+"\nsecond"), "0 (캐시 0%) · 출력 0", "입력 0 · 캐시 0 · 출력 0", strings.Repeat("😀", 159) + "…", 0},
	} {
		row = consoleEvent(store.Event{Kind: "model_response", Payload: tc.payload})
		if row["usage"] != tc.usage || row["usage_title"] != tc.title || row["calls"] != tc.calls || row["message"] != tc.message || row["text"] != tc.message {
			t.Fatal(row, tc)
		}
	}
	testConsoleEditFields(t)
}

func testConsoleEditFields(t *testing.T) {
	var row consoleRow
	for _, tc := range []struct {
		payload, path  string
		removed, added int
	}{
		{`{"name":"edit_file","arguments":{"path":"a","old":"a\nb\n","new":"c\n"}}`, "a", 2, 1},
		{`{"name":"write_file","arguments":"{\"path\":\"b\",\"content\":\"a\\nb\\n\"}"}`, "b", -1, 2},
		{`{"name":"edit_file","arguments":{"path":"empty","old":"","new":""}}`, "empty", 0, 0},
	} {
		row = consoleEvent(store.Event{Kind: "tool_call", Payload: tc.payload})
		if row["path"] != tc.path || row["added"] != tc.added {
			t.Fatal(row)
		}
		removed, exists := row["removed"]
		if tc.removed >= 0 && removed != tc.removed || tc.removed < 0 && exists {
			t.Fatal(row)
		}
	}
	for _, payload := range []string{"invalid", `{"name":"edit_file","arguments":"invalid"}`} {
		row = consoleEvent(store.Event{Kind: "tool_call", Payload: payload})
		if _, exists := row["added"]; exists {
			t.Fatal(row)
		}
	}
}

func TestConsoleLogToolSummaries(t *testing.T) {
	t.Parallel()
	calls := []struct{ name, args, want string }{
		{"edit_file", `{"path":"a.go","old":"a\nb\n","new":"c\n"}`, "a.go · −2 +1줄"},
		{"read_file", `{"path":"a.go","offset":3,"limit":4}`, "a.go:3-6"},
		{"read_file", `{"path":"a.go"}`, "a.go"},
		{"list_dir", `{"path":"cmd"}`, "cmd"},
		{"delete_file", `{"path":"a.go"}`, "a.go"},
		{"search", `{"pattern":"func","path":"cmd"}`, "func · cmd"},
		{"run", `{"argv":["go","test","./..."]}`, "go test ./..."},
		{"write_file", `{"path":"a.go","content":"a\nb\n"}`, "a.go · 2줄"},
		{"submit", `{"summary":"one\ntwo"}`, "one"},
		{"ask_user", `{"question":"어느 쪽?"}`, "어느 쪽?"},
		{"other", `{"x":1}`, `{"x":1}`},
	}
	for _, tc := range calls {
		payload, _ := json.Marshal(map[string]any{"name": tc.name, "arguments": tc.args, "call_id": "call_a"})
		row := consoleEvent(store.Event{Kind: "tool_call", Payload: string(payload)})
		if row["label"] != tc.name || row["text"] != tc.want || row["call"] != "call_a" || row["more"] != true {
			t.Fatalf("%s: %+v", tc.name, row)
		}
	}
	testConsoleResults(t)
	payload := `{"Provider":"codex","Model":"m","Account":"a","Usage":{"Input":53066,"CachedInput":51584,"Output":163},"Items":[{"type":"message","content":[{"text":"first\nsecond"}]}]}`
	row := consoleEvent(store.Event{Kind: "model_response", Payload: payload})
	if row["model"] != "codex/m@a" || row["text"] != "first" || row["usage"] != "53k (캐시 97%) · 출력 163" || row["message"] != "first" {
		t.Fatal(row)
	}
	for _, kind := range []string{"tool_call", "tool_result"} {
		row := consoleEvent(store.Event{Kind: kind, Payload: `{"call_id":"","argv":["git","push"],"exit_code":0}`})
		if _, ok := row["call"]; ok {
			t.Fatal(row)
		}
	}
	row = consoleEvent(store.Event{Kind: "tool_call", Payload: `{"name":"ask_user","arguments":{"question":"` + strings.Repeat("한😀", 200) + `"}}`})
	if text := row["text"].(string); !utf8.ValidString(text) || utf8.RuneCountInString(text) > 160 || !strings.HasSuffix(text, "…") {
		t.Fatal(row)
	}
}

func testConsoleResults(t *testing.T) {
	cases := []struct{ payload, label, result, tone, call string }{
		{`{"call_id":"a","output":"one\ntwo\n[exit 1]"}`, "결과", "exit 1 · 2줄", "error", "a"},
		{`{"call_id":"a","output":"one\n[exit 0]"}`, "결과", "exit 0 · 1줄", "ok", "a"},
		{`{"output":"one\n[exit 0]\nprocess failed"}`, "결과", "exit 0 · 1줄", "error", ""},
		{`{"call_id":"a","output":"one\n[exit -1]\nexecute \"go\": context deadline exceeded\nsignal: killed"}`, "결과", "exit -1 · 1줄", "error", "a"},
		{`{"output":"one\n[exit 0]\nexecute \"go\": context deadline exceeded\nsignal: killed"}`, "결과", "exit 0 · 1줄", "error", ""},
		{`{"output":"tool_error: cannot read"}`, "결과", "tool_error: cannot read", "error", ""},
		{`{"output":"tool_denied: forbidden"}`, "결과", "tool_denied: forbidden", "error", ""},
		{`{"Argv":["go","test"],"ExitCode":1,"Duration":12000000000,"Stdout":"bG9uZw=="}`, "실패", "go test · exit 1 · 12s", "error", ""},
		{`{"Argv":["go","test"],"ExitCode":0}`, "결과", "go test · exit 0", "ok", ""},
		{`{"argv":["git","push"],"exit_code":1}`, "실패", "exit 1", "error", ""},
		{`{"argv":["git","push"],"exit_code":0}`, "결과", "exit 0", "ok", ""},
		{`{"output":"ok"}`, "결과", "ok", "ok", ""},
		{`{"output":"a\nb"}`, "결과", "2줄 · 3자", "ok", ""},
	}
	for _, tc := range cases {
		row := consoleEvent(store.Event{Kind: "tool_result", Payload: tc.payload})
		if row["label"] != tc.label || row["text"] != tc.result || row["result"] != tc.result || row["tone"] != tc.tone {
			t.Fatal(row, tc)
		}
		if tc.call != "" {
			if row["call"] != tc.call {
				t.Fatal(row)
			}
		} else if _, ok := row["call"]; ok {
			t.Fatal(row)
		}
	}
}

func TestConsoleLogEventDetail(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(`{"id":"g","title":"goal","spec":"spec","tasks":[{"id":"t","title":"task","spec":"spec","touches":["t.txt"]},{"id":"other","title":"other","spec":"spec","touches":["other.txt"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(context.Background(), goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
	id := seedRun(t, s, "implement", 1)
	old, newText, output := strings.Repeat("old 한😀\n", 40), strings.Repeat("new\n", 50), strings.Repeat("출력😀", 100)
	edit, _ := json.Marshal(map[string]any{"name": "edit_file", "arguments": map[string]string{"path": "a.go", "old": old, "new": newText}})
	result, _ := json.Marshal(map[string]string{"output": output})
	message := strings.Repeat("message\n", 50)
	item, _ := json.Marshal(map[string]any{"type": "message", "role": "user", "content": []any{map[string]string{"text": message}}})
	cases := []struct {
		kind, payload string
		wants         []string
	}{
		{"tool_call", string(edit), []string{"a.go\n\n--- old\n" + old, "+++ new\n" + newText}},
		{"tool_result", string(result), []string{output}},
		{"tool_result", `{"argv":["git","push"],"exit_code":1,"stdout":"out","stderr":"err"}`, []string{"git push · exit 1", "stdout:\nout", "stderr:\nerr"}},
		{"tool_result", `{"Argv":["go","test"],"ExitCode":0,"Duration":12000000000,"Stdout":"b3V0","Stderr":"ZXJy"}`, []string{"go test · exit 0 · 12s", "stdout:\nout", "stderr:\nerr"}},
		{"model_request", `{"Model":"m","Effort":"high","CacheKey":"key","Keep":2,"Append":[{"item":` + string(item) + `},{"response":0,"index":3},{"tool_result":"call_a"},{"item":{"type":"reasoning"}}]}`, []string{"Model m · Effort high · CacheKey key", "대화 6개 (유지 2 · 추가 4)", "user:\n" + message, "[응답 #0 item 3]", "[tool_result call_a]", "reasoning"}},
		{"model_request", `{"Items":[` + string(item) + `,{"type":"function_call"}]}`, []string{"대화 2개 (유지 0 · 추가 2)", "user:\n" + message, "function_call"}},
	}
	handler := uiHandler(s, dir, "127.0.0.1:1234", "127.0.0.1:1")
	for _, tc := range cases {
		if err := s.AppendEvent(context.Background(), id, tc.kind, tc.payload, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
			t.Fatal(err)
		}
		events, err := s.Events(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		seq := events[len(events)-1].Seq
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest("GET", fmt.Sprintf("http://127.0.0.1:1234/api/log/g/t?event=%d", seq), nil))
		var body struct {
			Seq        int64
			Kind, Text string
			Diff       *struct{ Path, Old, New string }
		}
		if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &body) != nil || body.Seq != seq || body.Kind != tc.kind {
			t.Fatal(response.Code, response.Body.String())
		}
		checkConsoleDiff(t, body.Diff, tc.payload == string(edit), old, newText)
		for _, want := range tc.wants {
			if !strings.Contains(body.Text, want) {
				t.Fatalf("missing %q: %s", want, body.Text)
			}
		}
		if strings.Contains(body.Text, "…") {
			t.Fatal(body.Text)
		}
	}
	testConsoleDetailInput(t, handler)
	testConsoleDetailText(t)
	testConsoleDiffLimit(t)
}

func checkConsoleDiff(t *testing.T, diff *struct{ Path, Old, New string }, edit bool, old, next string) {
	if !edit {
		if diff != nil {
			t.Fatal("unexpected diff", diff)
		}
		return
	}
	if diff == nil || diff.Path != "a.go" || diff.Old != old || diff.New != next {
		t.Fatal("edit diff", diff)
	}
}

func testConsoleDiffLimit(t *testing.T) {
	for _, tc := range []struct{ old, next, wantOld, wantNew string }{
		{strings.Repeat("😀", 199999), "가나다", strings.Repeat("😀", 199999), "가… 2자 더 (원문 보기)"},
		{strings.Repeat("한", 200001), "😀", strings.Repeat("한", 200000) + "… 2자 더 (원문 보기)", ""},
		{"", strings.Repeat("😀", 200001), "", strings.Repeat("😀", 200000) + "… 1자 더 (원문 보기)"},
	} {
		payload, _ := json.Marshal(map[string]any{"name": "edit_file", "arguments": map[string]string{"path": "a", "old": tc.old, "new": tc.next}})
		diff := consoleEditDiff(store.Event{Kind: "tool_call", Payload: string(payload)})
		if diff["path"] != "a" || diff["old"] != tc.wantOld || diff["new"] != tc.wantNew {
			t.Fatal("diff truncation")
		}
	}
	for _, tc := range []store.Event{
		{Kind: "tool_result", Payload: `{"name":"edit_file","arguments":{}}`},
		{Kind: "tool_call", Payload: `invalid`},
		{Kind: "tool_call", Payload: `{"name":"write_file","arguments":{}}`},
		{Kind: "tool_call", Payload: `{"name":"edit_file","arguments":"invalid"}`},
	} {
		if consoleEditDiff(tc) != nil {
			t.Fatal("unexpected diff", tc)
		}
	}
}

func testConsoleDetailInput(t *testing.T, handler http.Handler) {
	cases := []struct {
		path string
		code int
	}{
		{"/api/log/g/other?event=1", 404},
		{"/api/log/g/t?event=999999", 404},
		{"/api/log/g/t?event=1&after=0", 400},
		{"/api/log/g/t?event=1&attempt=1", 400},
		{"/api/log/g/t?event=1&run=1", 400},
		{"/api/log/g/t?event=abc", 400},
		{"/api/log/g/t?event=", 400},
		{"/api/log/g/t?event=1&event=2", 400},
	}
	for _, tc := range cases {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest("GET", "http://127.0.0.1:1234"+tc.path, nil))
		if response.Code != tc.code {
			t.Fatal(tc.path, response.Code, response.Body.String())
		}
	}
}

func testConsoleDetailText(t *testing.T) {
	response := `{"Provider":"codex","Model":"m","Account":"a","Tried":[{"Model":"old"}],"Usage":{"Input":10,"CachedInput":5,"Output":2},"Items":[{"type":"message","content":[{"text":"full\nmessage"}]},{"type":"function_call","name":"edit_file"},{"type":"reasoning","secret":"omit me"}]}`
	text := consoleEventDetail(store.Event{Kind: "model_response", Payload: response})
	for _, want := range []string{"codex/m@a", "Tried:", "old", "Input 10 · CachedInput 5 · Output 2", "full\nmessage", "function_call: edit_file"} {
		if !strings.Contains(text, want) {
			t.Fatal(text, want)
		}
	}
	if strings.Contains(text, "omit me") || strings.Contains(text, "reasoning") {
		t.Fatal(text)
	}
	payload, _ := json.Marshal(map[string]string{"output": strings.Repeat("😀", 200010)})
	text = consoleEventDetail(store.Event{Kind: "tool_result", Payload: string(payload)})
	if !utf8.ValidString(text) || !strings.HasSuffix(text, "… 10자 더 (원문 보기)") || !strings.HasPrefix(text, strings.Repeat("😀", 200000)) {
		t.Fatal("detail truncation")
	}
	for _, tc := range []struct{ payload, want string }{
		{`{"name":"write_file","arguments":{"path":"a","content":"full\ncontent"}}`, "a\n\nfull\ncontent"},
		{`{"name":"run","arguments":"{\"argv\":[\"go\",\"test\"]}"}`, "go test"},
		{`{"name":"read_file","arguments":{"path":"a"}}`, "{\n  \"path\": \"a\"\n}"},
	} {
		if got := consoleEventDetail(store.Event{Kind: "tool_call", Payload: tc.payload}); got != tc.want {
			t.Fatal(got, tc.want)
		}
	}
}
