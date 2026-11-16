package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func caseConsoleLogEventDetail(t *testing.T) {
	testHome(t)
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
		kind, payload, format string
		wants                 []string
	}{
		{"tool_call", string(edit), "text", []string{"a.go\n\n--- old\n" + old, "+++ new\n" + newText}},
		{"tool_result", string(result), "text", []string{output}},
		{"tool_result", `{"argv":["git","push"],"exit_code":1,"stdout":"out","stderr":"err"}`, "text", []string{"git push · exit 1", "stdout:\nout", "stderr:\nerr"}},
		{"tool_result", `{"Argv":["go","test"],"ExitCode":0,"Duration":12000000000,"Stdout":"b3V0","Stderr":"ZXJy"}`, "text", []string{"go test · exit 0 · 12s", "stdout:\nout", "stderr:\nerr"}},
		{"model_request", `{"Model":"m","Effort":"high","CacheKey":"key","Keep":2,"Append":[{"item":` + string(item) + `},{"response":0,"index":3},{"tool_result":"call_a"},{"item":{"type":"reasoning"}}]}`, "text", []string{"Model m · Effort high · CacheKey key", "대화 6개 (유지 2 · 추가 4)", "user:\n" + message, "[응답 #0 item 3]", "[tool_result call_a]", "reasoning"}},
		{"model_request", `{"Items":[` + string(item) + `,{"type":"function_call"}]}`, "text", []string{"대화 2개 (유지 0 · 추가 2)", "user:\n" + message, "function_call"}},
		{"model_response", `{"Provider":"codex","Model":"m","Usage":{"Input":10},"Tried":[{"Model":"old"}],"Items":[{"type":"message","content":[{"text":"**x**"}]},{"type":"function_call","name":"run"},{"type":"message","content":[{"text":"second"}]}]}`, "markdown", []string{"**x**", "second"}},
		{"model_response", `{"Items":[{"type":"function_call","name":"run"},{"type":"function_call","name":"read_file"}]}`, "markdown", []string{"호출: run, read_file"}},
		{"tool_call", `{"name":"submit","arguments":{"summary":"**x**"}}`, "markdown", []string{"summary: **x**"}},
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
			Seq                int64
			Kind, Text, Format string
			Diff               *struct{ Path, Old, New string }
		}
		if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &body) != nil {
			t.Fatal(response.Code, response.Body.String())
		}
		if got, want := fmt.Sprint(body.Seq, body.Kind, body.Format), fmt.Sprint(seq, tc.kind, tc.format); got != want {
			t.Fatal(got, want)
		}
		if tc.kind == "model_response" && body.Text != strings.Join(tc.wants, "\n\n") {
			t.Fatal("response body", body.Text)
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
	testConsoleDetailText(t, s, id, handler)
	testConsoleDiffLimit(t)
	checkConsoleLogModels(t, s, handler)
	checkConsoleInputLog(t, s, id, handler)
	checkConsoleBatchLog(t, s, id, handler)
	checkLogUsageDOM(t)
}

func checkConsoleInputLog(t *testing.T, s *store.Store, id int64, handler http.Handler) {
	for _, tc := range []struct {
		payload, label, text string
		inputs               []any
	}{
		{`{"Model":"m","Keep":2,"Append":[{"item":{}}],"Inputs":[{"id":59,"kind":"human_answer","question":23}]}`, "입력", "입력 59(사람 답) 전달 · 대화 3개", []any{map[string]any{"id": float64(59), "kind": "human_answer", "question": float64(23)}}},
		{`{"Items":[{}],"Inputs":[{"id":59,"kind":"human_answer","question":23},{"id":60,"kind":"tell","question":0}]}`, "입력", "입력 59(사람 답), 60(지시) 전달 · 대화 1개", []any{map[string]any{"id": float64(59), "kind": "human_answer", "question": float64(23)}, map[string]any{"id": float64(60), "kind": "tell", "question": float64(0)}}},
		{`{"Items":[{"text":"# Task input 59 (human_answer)"}]}`, "모델", "대화 1개", nil},
		{`{"Keep":2,"Refresh":true}`, "캐시 갱신", "캐시 갱신", nil},
	} {
		designOK(t, s.AppendEvent(t.Context(), id, "model_request", tc.payload, time.Now()))
		events, err := s.Events(t.Context(), id)
		designOK(t, err)
		seq := events[len(events)-1].Seq
		want := consoleRow{"label": tc.label, "text": tc.text, "inputs": nil, "more": true}
		if tc.inputs != nil {
			want["inputs"] = tc.inputs
		}
		checkConsoleBatchSummary(t, handler, id, seq, want)
	}
}

func checkLogUsageDOM(t *testing.T) {
	dir := consoleModuleDir(t, "console_dom_fixture.mjs")
	writeTestFile(t, dir+"/log_usage_test.mjs", `
import assert from 'node:assert/strict';
process.argv[2]='rows';
const {run,flush,$,document,requests,apiOverrides}=await import('./console_dom_fixture.mjs');
Object.getPrototypeOf(document.body).after=function(node){this.parentElement.insertBefore(node,this.nextElementSibling);};
const at='2026-10-17T00:00:00Z';
const title='입력 26,000 · 캐시 읽기 8,676 · 직전 입력 8,700 · 출력 30 · 히트 = 캐시 읽기 / 전체 입력 · 재사용 = 캐시 읽기 / 직전 입력';
const usage='입력 26k · 히트 33.4% · 재사용 100% · 출력 30';
const response=(seq,extra={})=>({seq,at,kind:'model_response',model:'m',message:'answer',calls:0,usage,usage_title:title,...extra});
const entry=events=>({run:501,header:'run 501 g/t/a1/implement-r1',open:true,events});
apiOverrides.set('/api/log/g/t',[entry([response(1)])]);
for(const [seq,text,format] of [[1,'**answer**','markdown'],[3,'tool body… 20자 더 (원문 보기)','text'],[6,'refresh body','markdown'],[5,'new result','text']])apiOverrides.set('/api/log/g/t?project=A&event='+seq,{seq,text,format});
await flush();await run('openTask("A/g/t")');await flush();
const key=(line,key)=>{line.focus();assert.equal(document.activeElement,line);line.dispatchEvent({type:'keydown',key,bubbles:true,preventDefault(){this.defaultPrevented=true;}});};
const check=(line,expected)=>{
 const detail=line.querySelector('.event-detail'),note=detail.querySelector('.event-usage-detail');
 assert.equal(line.getAttribute('aria-expanded'),'true');assert.equal(detail.hidden,false);
 assert.equal(note.textContent,expected);assert.ok(note.checkVisibility());
 assert.equal(note.hasAttribute('data-user'),false);assert.equal(note.querySelector('.markdown'),null);
 assert.ok(!detail.firstChild.contains(note),'platform explanation must stay outside the response body');
 assert.equal(detail.querySelectorAll('.event-usage-detail').length,1);return detail;
};
const first=$('log-run-501').querySelector('.event');
key(first,'Enter');await flush();const firstDetail=check(first,title);
assert.equal(firstDetail.firstChild.querySelector('.markdown').textContent,'answer');
assert.ok(!firstDetail.firstChild.textContent.includes(title),'usage was mixed into answer Markdown');
key(first,' ');assert.equal(firstDetail.hidden,true);const before=requests.length;
first.click();await flush();check(first,title);assert.equal(requests.length,before,'reopen discarded the body cache');
const frame=events=>run('events.handlers.log({data:'+JSON.stringify(JSON.stringify({project:'A',goal:'g',task:'t',runs:[entry(events)]}))+'})');
await frame([response(2,{message:'',calls:1})]);await flush();
assert.equal($('log-run-501').querySelectorAll('.event').length,1,'tool usage must wait for its call');
await frame([{seq:3,at,kind:'tool_call',label:'read_file',text:'file.go',call:'c',more:true}]);await flush();
const tool=$('log-run-501').querySelector('[data-kind="tool_call"]');
tool.querySelector('.event-usage').click();await flush();const toolDetail=check(tool,title);
assert.equal(toolDetail.firstChild.textContent,'tool body');assert.ok(toolDetail.querySelector('.source-cut'));
await frame([{seq:5,at,kind:'tool_result',call:'c',label:'read_file',result:'done',tone:'ok',more:true}]);await flush();
check(tool,title);assert.equal(toolDetail.firstChild.textContent,'new result');assert.equal(toolDetail.querySelector('.source-cut'),null);
assert.equal(toolDetail.firstChild.dataset.seq,'5','usage displaced the cached body slot');
key(tool,' ');key(tool,'Enter');await flush();check(tool,title);
const reason='입력 100 · 캐시 읽기 100 · 히트 = 캐시 읽기 / 전체 입력 · 재사용 — · 재사용: 비교 대상 아님';
await frame([response(6,{refresh:true,usage:'입력 100 · 히트 100.0% · 재사용 —',usage_title:reason})]);await flush();
const refresh=$('log-run-501').querySelectorAll('.event').at(-1);
refresh.click();await flush();check(refresh,reason);assert.equal(refresh.querySelector('.event-detail').firstChild.textContent,'refresh body');
await frame([response(6,{refresh:true})]);await flush();assert.equal($('log-run-501').querySelectorAll('.event').length,3);
check(first,title);check(refresh,reason);
console.log('PASS log usage: GET response Enter/Space/click, SSE pending tool usage and Refresh, exact plain explanation, body cache and truncation kept separate');
console.log('Environment: '+process.version+' '+process.platform+'/'+process.arch+'; shipped console assets, isolated DOM/API; native touch and layout not tested');
`)
	runConsoleBrowser(t, dir, "log_usage_test.mjs")
}

func checkConsoleBatchLog(t *testing.T, s *store.Store, id int64, handler http.Handler) {
	batch := `{"name":"edit_file","arguments":{"edits":[{"path":"b.go","old":"a\nb","new":"c"},{"path":"a.go","old":"d","new":"e\nf"},{"path":"b.go","old":"c","new":"g"}]}}`
	topPath := `{"name":"edit_file","arguments":{"path":"a.go","edits":[{"old":"d","new":"e\nf"},{"path":"a.go","old":"g","new":"h"}]}}`
	failure := "tool_error: a.go: old text occurs 0 times"
	denied := "tool_denied: .git/config: forbidden path"
	for _, tc := range []struct {
		kind, payload, text, summary, tone string
		path                               string
		removed, added                     int
	}{
		{"tool_call", batch, "b.go\n\n--- old\na\nb\n+++ new\nc\n\na.go\n\n--- old\nd\n+++ new\ne\nf\n\nb.go\n\n--- old\nc\n+++ new\ng", "b.go, a.go · −4 +4줄", "", "b.go, a.go", 4, 4},
		{"tool_call", topPath, "a.go\n\n--- old\nd\n+++ new\ne\nf\n\na.go\n\n--- old\ng\n+++ new\nh", "a.go · −2 +3줄", "", "a.go", 2, 3},
		{"tool_result", `{"output":"a.md: 1 lines, showing 1-1\n1: x\n\ntool_error: not found: \"b.md\"; \"./\" has [\"a.md\"]","items":2,"failed":1}`, "", `실패 1/2 · tool_error: not found: "b.md"; "./" has ["a.md"]`, "error", "", 0, 0},
		{"tool_result", `{"output":"b.go: 1 lines, showing 1-1\n1: c\n\n` + failure + `\n\nb.go: not applied\n\ntool_denied: later","items":4,"failed":2}`, "", "실패 2/4 · " + failure, "error", "", 0, 0},
		{"tool_result", `{"output":"b.go: 1 lines, showing 1-1\n1: c\n\n` + denied + `\n\na.go: not applied","items":3,"failed":1}`, "", "실패 1/3 · " + denied, "error", "", 0, 0},
		{"tool_result", `{"output":"b.go: 1 lines, showing 1-1\n1: c\n\n` + failure + `\n\nb.go: not applied\n\ntool_denied: later","items":2,"failed":2}`, "", failure, "error", "", 0, 0},
		{"tool_result", `{"output":"b.go: 1 lines, showing 1-1\n1: c\n\n` + failure + `\n\nb.go: not applied\n\ntool_denied: later"}`, "", failure, "error", "", 0, 0},
		{"tool_result", `{"output":"b.go: 1 lines, showing 1-1\n1: c\n\n` + denied + `\n\na.go: not applied"}`, "", denied, "error", "", 0, 0},
	} {
		if err := s.AppendEvent(t.Context(), id, tc.kind, tc.payload, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
			t.Fatal(err)
		}
		events, err := s.Events(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		seq := events[len(events)-1].Seq
		want := consoleRow{"text": tc.summary}
		if tc.kind == "tool_result" {
			want["tone"], want["result"] = tc.tone, tc.summary
		} else {
			want["path"], want["removed"], want["added"] = tc.path, tc.removed, tc.added
		}
		checkConsoleBatchSummary(t, handler, id, seq, want)
		if tc.kind != "tool_call" {
			continue
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest("GET", fmt.Sprintf("http://127.0.0.1:1234/api/log/g/t?event=%d", seq), nil))
		var detail struct {
			Text string
			Diff json.RawMessage
		}
		if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &detail) != nil || detail.Text != tc.text || detail.Diff != nil {
			t.Fatal("batch log detail", response.Code, response.Body.String())
		}
	}
}

func checkConsoleBatchSummary(t *testing.T, handler http.Handler, id, seq int64, want consoleRow) {
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest("GET", fmt.Sprintf("http://127.0.0.1:1234/api/log/g/t?run=%d", id), nil))
	var rows []struct{ Events []consoleRow }
	if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &rows) != nil || len(rows) != 1 {
		t.Fatal(response.Code, response.Body.String())
	}
	for _, event := range rows[0].Events {
		if fmt.Sprint(event["seq"]) != fmt.Sprint(seq) {
			continue
		}
		for key, value := range want {
			if fmt.Sprint(event[key]) != fmt.Sprint(value) {
				t.Fatalf("batch log %s: got %v, want %v", key, event[key], value)
			}
		}
		return
	}
	t.Fatal("batch event missing", seq)
}

func goalUpdateNote(t *testing.T, before, changed map[string]map[string]any) string {
	action := map[string]any{"action": "update_goal", "by": "human", "changed": changed}
	if before != nil {
		action["before"] = before
	}
	payload, err := json.Marshal(map[string]any{"operator_action": action})
	if err != nil {
		t.Fatal(err)
	}
	return string(payload)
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

func testConsoleDetailText(t *testing.T, s *store.Store, id int64, handler http.Handler) {
	response := `{"Provider":"codex","Model":"m","Account":"a","Tried":[{"Model":"old"}],"Usage":{"Input":10,"CachedInput":5,"Output":2},"Items":[{"type":"message","content":[{"text":"full\nmessage"}]},{"type":"function_call","name":"edit_file"},{"type":"reasoning","secret":"omit me"}]}`
	text := consoleEventDetail(store.Event{Kind: "model_response", Payload: response})
	if text != "full\nmessage" {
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
		{`{"name":"read_file","arguments":{"path":"a"}}`, "path: a"},
		{`{"name":"escalate","arguments":{"to":"human","reason":"1. a\n2. b"}}`, "to: human\n\nreason:\n1. a\n2. b"},
		{`{"name":"read_file","arguments":[1]}`, "[\n  1\n]"},
		{`{"name":"mystery","arguments":{"content":{"x":1},"text":"a\nb"}}`, "content:\n{\n  \"x\": 1\n}\n\ntext:\na\nb"},
	} {
		if got := consoleEventDetail(store.Event{Kind: "tool_call", Payload: tc.payload}); got != tc.want {
			t.Fatal(got, tc.want)
		}
	}
	checkConsoleGoalUpdateDiff(t, s, id, handler)
}

func checkConsoleGoalUpdateDiff(t *testing.T, s *store.Store, id int64, handler http.Handler) {
	oldDesign := "# Design\n## 0. 결과\nalpha\nb\nc\nd\ne\nf\ng\nh\ni\nzeta"
	newDesign := strings.Replace(strings.Replace(oldDesign, "alpha", "ALPHA", 1), "zeta", "ZETA", 1)
	update := goalUpdateNote(t,
		map[string]map[string]any{"goal": {"design": oldDesign}, "task": {"spec": "one paragraph"}},
		map[string]map[string]any{"goal": {"design": newDesign}, "task": {"spec": "one changed paragraph", "deps": []string{"g/p", "other/q"}}},
	)
	want := "## Goal design\n  # Design\n  ## 0. 결과\n- alpha\n+ ALPHA\n  b\n  c\n…\n  h\n  i\n- zeta\n+ ZETA\n\n## Task spec\n- one paragraph\n+ one changed paragraph\n\n## 선행\n+ g/p\n+ other/q"
	older := goalUpdateNote(t, nil, map[string]map[string]any{"goal": {"design": "next"}})
	for _, tc := range []struct {
		name, payload, text string
		diff                bool
	}{
		{"fields", update, want, true},
		{"prerequisite only", goalUpdateNote(t, map[string]map[string]any{}, map[string]map[string]any{"task": {"deps": []string{"p"}}}), "## 선행\n+ p", true},
		{"older note", older, consolePretty([]byte(older)), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := s.AppendEvent(context.Background(), id, "note", tc.payload, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
				t.Fatal(err)
			}
			events, err := s.Events(context.Background(), id)
			if err != nil {
				t.Fatal(err)
			}
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, httptest.NewRequest("GET", fmt.Sprintf("http://127.0.0.1:1234/api/log/g/t?event=%d", events[len(events)-1].Seq), nil))
			var body struct {
				Text      string
				DiffLines bool `json:"diff_lines"`
			}
			if recorder.Code != 200 || json.Unmarshal(recorder.Body.Bytes(), &body) != nil || body.DiffLines != tc.diff || body.Text != tc.text {
				t.Fatalf("detailed response: %d %s", recorder.Code, recorder.Body.String())
			}
		})
	}
	// A pair whose line counts multiply past the cap shows both values whole.
	var bigOld, bigNew strings.Builder
	for i := 0; i < 1001; i++ {
		fmt.Fprintf(&bigOld, "old%d\n", i)
		fmt.Fprintf(&bigNew, "new%d\n", i)
	}
	oversized := goalUpdateNote(t,
		map[string]map[string]any{"goal": {"spec": bigOld.String()}},
		map[string]map[string]any{"goal": {"spec": bigNew.String()}},
	)
	text := consoleEventDetail(store.Event{Kind: "note", Payload: oversized})
	if !strings.HasPrefix(text, "## Goal spec\n- old0\n- old1\n") || !strings.Contains(text, "- old1000\n+ new0\n+ new1\n") || !strings.HasSuffix(text, "+ new1000") || strings.Contains(text, "…") {
		t.Fatalf("oversized diff: %s", text[:120])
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

func checkConsoleLogModels(t *testing.T, s *store.Store, handler http.Handler) {
	id := seedRun(t, s, "implement", 2)
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct{ kind, payload, model string }{
		{"model_request", `{"Model":"requested"}`, ""},
		{"model_response", `{"Provider":"codex","Model":"first"}`, "codex/first"},
		{"model_response", `{"Provider":"claude","Model":"last"}`, "claude/last"},
		{"finished", "", "claude/last"},
	} {
		if tc.kind == "finished" {
			if err := s.FinishRun(t.Context(), id, "succeeded", "", "", at); err != nil {
				t.Fatal(err)
			}
		} else if err := s.AppendEvent(t.Context(), id, tc.kind, tc.payload, at); err != nil {
			t.Fatal(err)
		}
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest("GET", fmt.Sprintf("http://127.0.0.1:1234/api/log/g/t?run=%d", id), nil))
		var rows []struct {
			Run   int64
			Model *string
		}
		if recorder.Code != 200 || json.Unmarshal(recorder.Body.Bytes(), &rows) != nil || len(rows) != 1 || rows[0].Run != id || rows[0].Model == nil || *rows[0].Model != tc.model {
			t.Fatal(tc.kind, recorder.Code, recorder.Body.String())
		}
	}
}
