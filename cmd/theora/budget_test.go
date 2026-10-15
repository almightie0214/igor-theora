package main

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func taskBudgetBlock(t *testing.T, s *store.Store, ref graph.TaskRef, lines ...bool) int64 {
	ctx := context.Background()
	task, err := s.Task(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := graph.Next(task, graph.Event{Kind: graph.AttemptStarted})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyTransition(ctx, ref, tr, time.Now()); err != nil {
		t.Fatal(err)
	}
	task, err = s.Task(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	stage, kind, result, reason := "implement", graph.BudgetExhausted, `{"budget":"limit"}`, "tokens=5/5 duration=1m/1h"
	if len(lines) > 0 && lines[0] {
		stage, kind, result, reason = "gate", graph.LineBudgetExceeded, `{"line_budget":{"stage":"candidate","over":{"core_lines":10}}}`, "core_lines 110/100"
	}
	id, err := s.StartRun(ctx, store.Run{GoalID: ref.GoalID, TaskID: ref.ID, Stage: stage, Attempt: 1, Round: 1, StartedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(ctx, id, "failed", kind, result, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	tr, err = graph.Next(task, graph.Event{Kind: graph.AttemptFailed, Failure: kind, LimitReached: true, Reason: reason, MaxAttempts: 3})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyTransition(ctx, ref, tr, time.Now()); err != nil {
		t.Fatal(err)
	}
	return id
}

func checkLineGrantEvidence(t *testing.T, mode string, events []store.Event) {
	if strings.HasPrefix(mode, "line-") && (len(events) != 1 || !strings.Contains(events[0].Payload, `"line_grant"`) || !strings.Contains(events[0].Payload, `"core_lines":10`)) {
		t.Fatalf("line grant evidence %+v", events)
	}
}

func TestTaskGrantCommand(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"cli", "http", "line-cli", "line-http"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			dir, s := projectStore(t)
			seedTask(t, s)
			ctx := context.Background()
			ref := graph.TaskRef{GoalID: "g", ID: "t"}
			id := taskBudgetBlock(t, s, ref, strings.HasPrefix(mode, "line-"))
			if strings.HasSuffix(mode, "cli") {
				code, _, stderr := invoke(t, dir, "task", "grant", "g/t", "finish the remaining work")
				if code != 0 {
					t.Fatalf("CLI: %d %s", code, stderr)
				}
			} else {
				req := httptest.NewRequest("POST", "http://127.0.0.1:7470/task/grant", strings.NewReader("task=g%2Ft&reason=finish+the+remaining+work"))
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				resp := httptest.NewRecorder()
				uiHandler(s, dir, "127.0.0.1:7470", testWakeAddress(t)).ServeHTTP(resp, req)
				if resp.Code != 200 {
					t.Fatalf("HTTP: %d %s", resp.Code, resp.Body.String())
				}
				// Each HTTP call has its own body; the handler adds project context
				// to a request copy, so its parsed form is not cached on this fixture.
				req = httptest.NewRequest("POST", "http://127.0.0.1:7470/task/grant", strings.NewReader("task=g%2Ft&reason=finish+the+remaining+work"))
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				resp = httptest.NewRecorder()
				uiHandler(s, dir, "127.0.0.1:7470", testWakeAddress(t)).ServeHTTP(resp, req)
				if resp.Code != 409 {
					t.Fatalf("non-budget grant: %d", resp.Code)
				}
			}
			task, err := s.Task(ctx, ref)
			if err != nil || task.Status != graph.ReadyStatus || task.Attempt != 1 {
				t.Fatalf("grant state: %+v %v", task, err)
			}
			events, err := s.Events(ctx, id)
			checkLineGrantEvidence(t, mode, events)
			if err != nil || len(events) != 1 || !strings.Contains(events[0].Payload, `"by":"human"`) || !strings.Contains(events[0].Payload, "finish the remaining work") {
				t.Fatalf("grant evidence: %+v %v", events, err)
			}
		})
	}
}
