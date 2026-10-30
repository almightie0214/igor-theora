package main

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func caseHistoricalBudgetRestart(t *testing.T) {
	for _, failure := range []string{"budget_exhausted", "line_budget"} {
		for _, boundary := range []string{"cli", "http"} {
			t.Run(failure+"/"+boundary, func(t *testing.T) {
				testHome(t)
				dir, s := projectStore(t)
				seedTask(t, s)
				ctx, at := t.Context(), time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
				id, err := s.StartRun(ctx, store.Run{GoalID: "g", TaskID: "t", Stage: "implement", Attempt: 1, Round: 1, StartedAt: at})
				designOK(t, err)
				designOK(t, s.FinishRun(ctx, id, "failed", graph.Failure(failure), `{"budget":"limit"}`, store.Usage{}, at))
				payload := `{"budget_grant":{"by":"human","reason":"stored reason"}}`
				if failure == "line_budget" {
					payload = `{"line_grant":{"by":"human","reason":"stored reason","over":{"core_lines":10}}}`
				}
				designOK(t, s.AppendEvent(ctx, id, "note", payload, at))
				compareSQL(t, compareDB(t, dir), `UPDATE tasks SET status='blocked',attempt=1,blocked_reason=? WHERE goal_id='g' AND id='t'`, failure+": historical limit")
				if boundary == "cli" {
					code, _, stderr := invoke(t, dir, "task", "retry", "g/t")
					if code != 0 {
						t.Fatalf("CLI: %d %s", code, stderr)
					}
				} else {
					req := httptest.NewRequest("POST", "http://127.0.0.1:7470/task/retry", strings.NewReader("task=g%2Ft"))
					req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
					resp := httptest.NewRecorder()
					uiHandler(s, dir, "127.0.0.1:7470", testWakeAddress(t)).ServeHTTP(resp, req)
					if resp.Code != 200 {
						t.Fatalf("HTTP: %d %s", resp.Code, resp.Body.String())
					}
				}
				task, err := s.Task(ctx, graph.TaskRef{GoalID: "g", ID: "t"})
				designOK(t, err)
				if task.Status != graph.ReadyStatus || task.Attempt != 0 || task.BlockedReason != "" {
					t.Fatalf("restart state: %+v %v", task, err)
				}
				run, err := s.LastRun(ctx, graph.TaskRef{GoalID: "g", ID: "t"}, "implement")
				designOK(t, err)
				if string(run.Failure) != failure {
					t.Fatalf("history changed: %+v %v", run, err)
				}
				events, err := s.Events(ctx, id)
				designOK(t, err)
				if len(events) != 2 || events[0].Payload != payload || !strings.Contains(events[1].Payload, `"action":"retry"`) {
					t.Fatalf("history and restart action: %+v %v", events, err)
				}
				if text := consoleGet(t, s, dir, "/api/log/g/t?event=1"); !strings.Contains(text, "stored reason") {
					t.Fatalf("historical approval is unreadable: %s", text)
				}
			})
		}
	}
}
