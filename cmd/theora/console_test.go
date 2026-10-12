package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func consoleIndex(t *testing.T) string {
	data, err := consoleFiles.ReadFile("console/index.html")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func consoleGet(t *testing.T, s *store.Store, dir, path string) string {
	req := httptest.NewRequest("GET", "http://localhost:1234"+path, nil)
	out := httptest.NewRecorder()
	uiHandler(s, dir, "127.0.0.1:1234", "127.0.0.1:1").ServeHTTP(out, req)
	if out.Code != 200 {
		t.Fatalf("%s: %d %s", path, out.Code, out.Body)
	}
	return out.Body.String()
}

func TestConsoleSnapshotHidesClosedAndDone(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	seedTask(t, s)
	seedStatusFixGoal(t, s, "done")
	if _, err := s.CloseGoal(context.Background(), "g", "retired", "human"); err != nil {
		t.Fatal(err)
	}
	var d consoleData
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/snapshot")), &d); err != nil {
		t.Fatal(err)
	}
	if len(d.Tasks) != 0 || len(d.Inbox) != 0 || d.Counts["done"] != 1 {
		t.Fatalf("snapshot: %+v", d)
	}
	if text := consoleGet(t, s, dir, "/api/done"); !strings.Contains(text, "fix-7-1") {
		t.Fatal(text)
	}
}

func TestConsoleLogSummaries(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	seedTask(t, s)
	id := seedRun(t, s, "implement", 2)
	ctx := context.Background()
	cases := []struct{ kind, payload, label, text string }{
		{"model_request", `{"Items":[{},{}]}`, "모델", "대화 2개"},
		{"model_request", `{"Keep":3,"Append":[{},{}]}`, "모델", "대화 5개"},
		{"model_response", `{"Model":"m","Usage":{"Input":10,"CachedInput":6,"Output":3},"Items":[{"type":"message","content":[{"text":"hello"}]}]}`, "모델", "hello"},
		{"tool_call", `{"name":"read_file","arguments":"{\"path\":\"a.go\"}"}`, "read_file", "a.go"},
		{"tool_result", `{"output":"line one\nline two"}`, "결과", "2줄 · 17자"},
		{"note", `{"needs_input":{"question":"질문?","context":"context"}}`, "needs_input", "질문?"},
		{"note", `{"operator_answer":{"Question":"질문?","Answer":"답","by":"human"}}`, "operator_answer", "답"},
		{"note", `{"operator_answer":{"question":"질문?","answer":"답","by":"human"}}`, "operator_answer", "답"},
		{"note", `{"operator_action":{"reason":"중단"}}`, "operator_action", "중단"},
	}
	for _, tc := range cases {
		if err := s.AppendEvent(ctx, id, tc.kind, tc.payload, time.Now()); err != nil {
			t.Fatal(err)
		}
		row := consoleEvent(store.Event{Kind: tc.kind, Payload: tc.payload})
		if row["label"] != tc.label || row["text"] != tc.text {
			t.Fatalf("%s: %+v", tc.kind, row)
		}
	}
	var rows []struct {
		Run    int64 `json:"run"`
		Open   bool  `json:"open"`
		Header string
		Events []struct {
			Seq         int64
			Label, Text string
		}
	}
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/log/g/t")), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || !rows[0].Open || len(rows[0].Events) != len(cases) || !strings.Contains(rows[0].Header, "implement-r2") {
		t.Fatal(rows)
	}
	after := rows[0].Events[2].Seq
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, fmt.Sprintf("/api/log/g/t?after=%d&run=%d&attempt=1", after, id))), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || !rows[0].Open || len(rows[0].Events) != len(cases)-3 || rows[0].Events[0].Seq <= after {
		t.Fatal(rows)
	}
}

func TestConsoleLogRuneBoundaries(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"note", "tool_call", "tool_result", "model_response"} {
		long := strings.Repeat("한😀", 120)
		payload := map[string]string{"note": fmt.Sprintf(`{"question":%q}`, long), "tool_call": fmt.Sprintf(`{"name":"run","arguments":%q}`, long), "tool_result": fmt.Sprintf(`{"output":%q}`, long), "model_response": fmt.Sprintf(`{"Items":[{"type":"message","content":[{"text":%q}]}]}`, long)}[kind]
		text := consoleEvent(store.Event{Kind: kind, Payload: payload})["text"].(string)
		if !utf8.ValidString(text) || utf8.RuneCountInString(text) > 160 || strings.Contains(text, long) {
			t.Fatal(text)
		}
		row := consoleEvent(store.Event{Kind: kind, Payload: payload})
		if row["more"] != true {
			t.Fatal(row)
		}
		if kind != "tool_result" && !strings.HasSuffix(text, "…") {
			t.Fatal(text)
		}
	}
}

func TestConsoleUsageUncachedFirst(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	seedTask(t, s)
	id := seedRun(t, s, "implement", 1)
	if err := s.FinishRun(context.Background(), id, "succeeded", "", `{}`, store.Usage{Input: 100, CachedInput: 80, Output: 7}, time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, by := range []string{"goal", "stage"} {
		var data struct {
			Rows []struct {
				ID                                    string
				Uncached, Input, Cached, Output, Runs int
			}
			Total struct{ Uncached int }
		}
		if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/usage?by="+by)), &data); err != nil {
			t.Fatal(err)
		}
		if len(data.Rows) != 1 || data.Rows[0].ID == store.BriefGoal || data.Rows[0].Uncached != 20 || data.Rows[0].Input != 100 || data.Rows[0].Cached != 80 || data.Total.Uncached != 20 {
			t.Fatal(data)
		}
	}
	data, err := consoleFiles.ReadFile("console/views.js")
	if err != nil {
		t.Fatal(err)
	}
	requireConsoleSequence(t, string(data),
		"export function usageSummary(totals)",
		"[['uncached','uncached 입력'],['input','전체 입력 (캐시 포함)'],['output','출력'],['responses' in totals?'responses':'runs','responses' in totals?'응답 수':'run 수']]",
		"export function usage(data,goals=[],by='goal')",
		"const model='responses' in data.total;",
		"[['uncached','uncached 입력'],['input','전체 입력 (캐시 포함)'],['output','출력'],[model?'responses':'runs',model?'응답 수':'run 수']]")
}

func TestConsoleQuotasReadStoreOnly(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	// Deliberately not a valid OAuth file: this route only needs existence and public metadata.
	path := filepath.Join(dir, ".theora", "config", "codex-auth.json")
	raw := `{"account_id":"test-account","access_token":"secret-access","refresh_token":"secret-refresh","expires_at":"2020-01-01T00:00:00Z"}`
	writeTestFile(t, path, raw)
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := s.SaveQuota(context.Background(), "codex", store.Quota{Plan: "pro", Credits: "12", CreditState: "usable", Windows: []store.QuotaWindow{{Label: "1주", UsedPercent: 88}}}, at); err != nil {
		t.Fatal(err)
	}
	text := consoleGet(t, s, dir, "/api/quotas")
	for _, part := range []string{`"connected":true`, `"account":"test-account"`, `"used_percent":88`, `"plan":"pro"`, `"credit_state":"usable"`, `"provider":"claude"`, `"provider":"xai"`} {
		if !strings.Contains(text, part) {
			t.Fatal(text)
		}
	}
	if strings.Contains(text, "secret-") {
		t.Fatal("credential leak", text)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != raw {
		t.Fatalf("auth changed: %s %v", data, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	text = consoleGet(t, s, dir, "/api/quotas")
	if strings.Contains(text, `"connected":true`) || !strings.Contains(text, `"used_percent":88`) {
		t.Fatal(text)
	}
}

func TestConsoleRoutesAndHeaders(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	seedTask(t, s)
	handler := uiHandler(s, dir, "127.0.0.1:1234", "127.0.0.1:1")
	for _, path := range []string{"/", "/tasks", "/done", "/projects", "/usage-view", "/settings", "/settings/accounts", "/settings/roles", "/settings/notify", "/static/console.css", "/static/console.js", "/static/views.js", "/api/snapshot", "/api/done", "/api/task/g/t", "/api/log/g/t", "/api/usage", "/api/quotas", "/api/settings"} {
		t.Run(path, func(t *testing.T) {
			req := httptest.NewRequest("GET", "http://localhost:1234"+path, nil)
			out := httptest.NewRecorder()
			handler.ServeHTTP(out, req)
			if out.Code != 200 || out.Header().Get("Content-Security-Policy") != "default-src 'self'" || out.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("%d %s %v", out.Code, out.Body, out.Header())
			}
			req.Method = "POST"
			allow := "GET"
			if path == "/settings/roles" {
				req.Method = "PUT"
				allow = "GET, POST"
			}
			out = httptest.NewRecorder()
			handler.ServeHTTP(out, req)
			if out.Code != 405 || out.Header().Get("Allow") != allow {
				t.Fatal(out)
			}
			req.Method = "GET"
			req.Host = "foreign.test:1234"
			out = httptest.NewRecorder()
			handler.ServeHTTP(out, req)
			if out.Code != 403 {
				t.Fatal(out)
			}
		})
	}
	for _, path := range []string{"/settings/nope", "/static/index.html", "/static/../ui.go", "/api/nope", "/api/task/g/t/extra", "/tasks/extra"} {
		req := httptest.NewRequest("GET", "http://localhost:1234"+path, nil)
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, req)
		if out.Code != 404 {
			t.Fatalf("%s: %d", path, out.Code)
		}
	}
	for _, site := range []string{"cross-site", "same-site"} {
		req := httptest.NewRequest("GET", "http://localhost:1234/api/settings", nil)
		req.Header.Set("Sec-Fetch-Site", site)
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, req)
		if out.Code != http.StatusForbidden {
			t.Fatal(out)
		}
	}
}

func TestConsoleUnknownRoutesRespectMethod(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	handler := uiHandler(s, dir, "127.0.0.1:1234", "127.0.0.1:1")
	for _, path := range []string{"/nope", "/api/nope", "/static/nope.js", "/settings/nope"} {
		for _, method := range []string{"GET", "POST", "PUT", "HEAD"} {
			req := httptest.NewRequest(method, "http://localhost:1234"+path, nil)
			out := httptest.NewRecorder()
			handler.ServeHTTP(out, req)
			code, allow := http.StatusMethodNotAllowed, "GET"
			if method == "GET" {
				code, allow = http.StatusNotFound, ""
			}
			if out.Code != code || out.Header().Get("Allow") != allow {
				t.Fatalf("%s %s: %d Allow=%q; want %d Allow=%q", method, path, out.Code, out.Header().Get("Allow"), code, allow)
			}
		}
	}
}

func TestConsoleInvalidQueries(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	handler := uiHandler(s, dir, "127.0.0.1:1234", "127.0.0.1:1")
	for _, path := range []string{"/api/done?page=-1", "/api/done?page=no", "/api/usage?by=no", "/api/task/g/no", "/api/log/g/t?after=-1", "/api/log/g/t?after=no", "/api/log/g/t?after=1&after=2", "/api/log/g/t?attempt=0", "/api/log/g/t?run=oops", "/api/log/g/t?unknown=1"} {
		req := httptest.NewRequest("GET", "http://localhost:1234"+path, nil)
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, req)
		if out.Code != 400 || !strings.Contains(out.Body.String(), `"error":`) {
			t.Fatalf("%s: %d %s", path, out.Code, out.Body)
		}
	}
}

func seedStatusFixGoal(t *testing.T, s *store.Store, status string) {
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(`{"id":"fix-7-1","title":"fix","spec":"fix","tasks":[{"id":"fix","title":"fix","spec":"fix","touches":["fix.txt"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(context.Background(), goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
	ref := graph.TaskRef{GoalID: "fix-7-1", ID: "fix"}
	switch status {
	case "closed":
		transitionTask(t, s, ref, graph.Event{Kind: graph.Close, Reason: "operator"})
	case "blocked":
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.GateFailed, MaxAttempts: 1})
	case "done":
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "fixed"})
	}
}
