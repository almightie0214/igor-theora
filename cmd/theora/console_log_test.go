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

func TestConsoleLogStoredAnswer(t *testing.T) {
	for _, tc := range []struct{ name, answer, want string }{
		{"short", "Use the integration branch.", "Use the integration branch."},
		{"runes", strings.Repeat("답😀", 100), strings.Repeat("답😀", 80) + "…"},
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
				Events []struct{ Label, Text string }
			}
			if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/log/g/t")), &runs); err != nil {
				t.Fatal(err)
			}
			if len(runs) != 1 || len(runs[0].Events) != 1 {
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
		cancel()
		if err := <-done; err != nil {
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
