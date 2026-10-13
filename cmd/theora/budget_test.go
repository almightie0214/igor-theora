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

func taskBudgetBlock(t *testing.T, s *store.Store, ref graph.TaskRef) int64 {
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
	id, err := s.StartRun(ctx, store.Run{GoalID: ref.GoalID, TaskID: ref.ID, Stage: "implement", Attempt: 1, Round: 1, StartedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(ctx, id, "failed", graph.BudgetExhausted, `{"budget":"limit"}`, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	tr, err = graph.Next(task, graph.Event{Kind: graph.AttemptFailed, Failure: graph.BudgetExhausted, LimitReached: true, Reason: "tokens=5/5 duration=1m/1h", MaxAttempts: 3})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyTransition(ctx, ref, tr, time.Now()); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestTaskGrantCommand(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"cli", "http"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			dir, s := projectStore(t)
			seedTask(t, s)
			ctx := context.Background()
			ref := graph.TaskRef{GoalID: "g", ID: "t"}
			id := taskBudgetBlock(t, s, ref)
			if mode == "cli" {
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
			if err != nil || len(events) != 1 || !strings.Contains(events[0].Payload, `"by":"human"`) || !strings.Contains(events[0].Payload, "finish the remaining work") {
				t.Fatalf("grant evidence: %+v %v", events, err)
			}
		})
	}
}
