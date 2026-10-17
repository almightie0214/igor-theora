package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestConsoleLogDesignStream(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	seedTask(t, s)
	id := seedRun(t, s, "implement", 1)
	ctx := context.Background()
	for _, payload := range []string{`{"message":"ordinary"}`, `{"design_stream":{"request":1,"attempt":1,"item":0,"kind":"reply","op":"append","text":"preview"}}`} {
		if err := s.AppendEvent(ctx, id, "note", payload, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest("GET", "/api/log/g/t", nil)
	runs, err := consoleLog(req, s)
	if err != nil {
		t.Fatal(err)
	}
	after := checkConsoleLogPrefix(t, runs, 0)
	events := runs[0]["events"].([]consoleRow)
	if len(events) != 2 || events[0]["design_stream"] != nil || events[0]["text"] != "ordinary" {
		t.Fatal(events)
	}
	if events[1]["design_stream"] != true || events[1]["label"] != nil || events[1]["text"] != nil || events[1]["call"] != nil {
		t.Fatal(events[1])
	}
	runs, err = consoleLog(httptest.NewRequest("GET", fmt.Sprintf("/api/log/g/t?after=%d", after), nil), s)
	if err != nil || checkConsoleLogPrefix(t, runs, after) != after {
		t.Fatalf("cursor=%d runs=%v error=%v", after, runs, err)
	}
	handler := uiHandler(s, dir, "127.0.0.1:1234", "127.0.0.1:1")
	script := servedConsoleText(t, handler, "/static/console.js")
	appendRow := consoleScriptRange(t, script, "function appendLogEvent(", "function logEventText(")
	guard := "if(e.kind==='note'&&e.design_stream===true)return;"
	if !strings.HasPrefix(strings.TrimSpace(strings.TrimPrefix(appendRow, "function appendLogEvent(section,e,open,key) {")), guard) {
		t.Fatal("presentation guard must run before row rendering")
	}
	requireConsoleText(t, appendRow, "const line=drawLogRow(section,e,open,key)", "const pair=logPair(section,e)")
	requireConsoleText(t, script, "for(const e of run.events){if(!section.eventSeqs.has(e.seq)){appendLogEvent(section,e,run.open,key);section.eventSeqs.add(e.seq);}after=Math.max(after,e.seq);}", "state.after=Math.max(state.after,drawLogRun(section,run,key))")
}

func TestConsoleLogStoredAnswer(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, answer, want string }{
		{"short", "Use the integration branch.", "Use the integration branch."},
		{"runes", strings.Repeat("답😀", 100), strings.Repeat("답😀", 79) + "답…"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, s := projectStore(t)
			ref := seedTask(t, s)
			transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
			id := seedRun(t, s, "implement", 1)
			question := strings.Repeat("Long question that must not hide the answer. ", 20)
			if err := s.FinishRun(context.Background(), id, "failed", graph.NeedsInput, `{}`, store.Usage{}, time.Now()); err != nil {
				t.Fatal(err)
			}
			transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.NeedsInput, Question: question, MaxAttempts: 1})
			if err := s.Answer(context.Background(), ref, tc.answer, "human"); err != nil {
				t.Fatal(err)
			}
			var runs []struct {
				Open   bool `json:"open"`
				Events []struct{ Label, Text string }
			}
			if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/log/g/t")), &runs); err != nil {
				t.Fatal(err)
			}
			if len(runs) != 1 || runs[0].Open || len(runs[0].Events) != 1 {
				t.Fatal(runs)
			}
			note := runs[0].Events[0]
			if note.Label != "operator_answer" || note.Text != tc.want {
				t.Fatalf("stored answer summary: %+v", note)
			}
		})
	}
}

// A second store connection models the engine process. Every visible global
// cursor must cover the whole prefix, even while both Task runs are appending.
func TestConsoleLogConcurrentRuns(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	seedTask(t, s)
	a, b := seedRun(t, s, "implement", 1), seedRun(t, s, "maestro", 1)
	writer, err := store.Open(filepath.Join(dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	done := make(chan error, 1)
	started := make(chan struct{})
	go func() {
		close(started)
		for i := 0; i < 100; i++ {
			for _, id := range []int64{a, b} {
				if err := writer.AppendEvent(ctx, id, "note", `{"message":"new"}`, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
					done <- err
					return
				}
			}
		}
		done <- nil
	}()
	defer func() {
		// Seeing the last event does not mean AppendEvent has returned from
		// its commit. Join the writer before cancelling its context.
		err := <-done
		cancel()
		if err != nil {
			t.Error(err)
		}
	}()
	<-started
	after := int64(0)
	for after < 200 {
		req := httptest.NewRequest("GET", fmt.Sprintf("http://localhost/api/log/g/t?after=%d", after), nil).WithContext(ctx)
		runs, err := consoleLog(req, s)
		if err != nil {
			t.Fatal(err)
		}
		after = checkConsoleLogPrefix(t, runs, after)
	}
}

func checkConsoleLogPrefix(t *testing.T, runs []consoleRow, after int64) int64 {
	seen := map[int64]bool{}
	next := after
	for _, run := range runs {
		for _, event := range run["events"].([]consoleRow) {
			seq := event["seq"].(int64)
			if seq <= after || seen[seq] {
				t.Fatalf("duplicate or old event %d after %d", seq, after)
			}
			seen[seq] = true
			next = max(next, seq)
		}
	}
	for seq := after + 1; seq <= next; seq++ {
		if !seen[seq] {
			t.Fatalf("cursor %d skipped event %d", next, seq)
		}
	}
	return next
}

func TestConsoleLogOpenRunLast(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	seedTask(t, s)
	implement := seedRun(t, s, "implement", 1)
	maestro := seedRun(t, s, "maestro", 1)
	ctx := context.Background()
	if err := s.FinishRun(ctx, maestro, "succeeded", "", `{}`, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 10, 8, 11, 25, 0, 0, time.UTC)
	if err := s.AppendEvent(ctx, implement, "note", `{"message":"work"}`, at); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(ctx, maestro, "note", `{"message":"done"}`, at); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{"", "?after=0", "?after=1"} {
		mustConsoleLogOpenOrder(t, s, dir, query, []int64{maestro, implement}, implement)
	}
	if err := s.FinishRun(ctx, implement, "succeeded", "", `{}`, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{"", "?after=0", "?after=1"} {
		mustConsoleLogOpenOrder(t, s, dir, query, []int64{implement, maestro}, 0)
	}
}

func mustConsoleLogOpenOrder(t *testing.T, s *store.Store, dir, query string, want []int64, openID int64) {
	text := consoleGet(t, s, dir, "/api/log/g/t"+query)
	var rows []struct {
		Run    int64  `json:"run"`
		Open   bool   `json:"open"`
		Header string `json:"header"`
	}
	if err := json.Unmarshal([]byte(text), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != len(want) {
		t.Fatalf("%s: %s", query, text)
	}
	for i, id := range want {
		wantOpen := openID != 0 && id == openID
		if rows[i].Run != id || rows[i].Open != wantOpen || !strings.Contains(rows[i].Header, fmt.Sprintf("[%s]", map[bool]string{true: "running", false: "succeeded"}[wantOpen])) {
			t.Fatalf("%s: %+v", query, rows)
		}
	}
	if !strings.Contains(text, `"open":false`) || (openID != 0) != strings.Contains(text, `"open":true`) {
		t.Fatalf("%s: %s", query, text)
	}
}

func TestConsoleLogOpenRunAssets(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	handler := uiHandler(s, dir, "127.0.0.1:1234", "127.0.0.1:1")
	script := servedConsoleText(t, handler, "/static/console.js")
	style := servedConsoleText(t, handler, "/static/console.css")
	start := strings.Index(script, "let section=$('log-run-'+run.run);")
	if start < 0 {
		t.Fatal("log section lookup missing")
	}
	window := script[start:]
	if end := strings.Index(window, "for(const e of run.events)"); end > 0 {
		window = window[:end]
	}
	createAt := strings.Index(window, "if(!section){")
	if createAt < 0 {
		t.Fatal("section create missing")
	}
	block := window[createAt:]
	closeAt := strings.Index(block, "}")
	if closeAt < 0 || !strings.Contains(block[:closeAt], "box.append(section)") {
		t.Fatal("new section is not appended inside the create condition")
	}
	if strings.Contains(block[closeAt+1:], "box.append(section)") {
		t.Fatal("existing section is moved during refresh")
	}
	requireConsoleText(t, window, "classList.toggle('run-open',!!run.open)", "run.open")
	ruleAt := strings.Index(style, ".run-open")
	if ruleAt < 0 {
		t.Fatal("missing .run-open")
	}
	rule := style[ruleAt:]
	if end := strings.Index(rule, "}"); end >= 0 {
		rule = rule[:end]
	}
	if !strings.Contains(rule, "background:var(--bg-sub)") || !strings.Contains(rule, "font-weight:500") || strings.Contains(rule, "border-left") {
		t.Fatalf("open run heading: %s", rule)
	}
}
