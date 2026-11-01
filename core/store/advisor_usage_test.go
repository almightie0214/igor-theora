package store

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func checkUsageAttributesAdvisorTokens(t *testing.T) {
	for _, lane := range []bool{false, true} {
		t.Run(fmt.Sprintf("lane=%t", lane), func(t *testing.T) {
			s := newStore(t)
			ref := addTasks(t, s)
			ctx := context.Background()
			at := time.Date(2026, 10, 21, 0, 0, 0, 0, time.UTC)
			root, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 2, Stage: "implement", StartedAt: at})
			if err != nil {
				t.Fatal(err)
			}
			owner := root
			implement := Usage{Input: 11, CachedInput: 3, Output: 2}
			if lane {
				owner, err = s.StartRun(ctx, Run{GoalID: LanesGoal, TaskID: LanesTask, ParentRun: root, Attempt: 1, Round: 2, Stage: "implement", StartedAt: at})
				if err != nil {
					t.Fatal(err)
				}
				implement = Usage{Input: 34, CachedInput: 10, Output: 7}
			}
			d, err := s.RecordDecision(ctx, Decision{RunID: owner, Goal: ref.GoalID, Task: ref.ID, Attempt: 1, Round: 2, Lane: lane, CallID: "choice", Situation: "ownership", Choice: "keep one owner", Reason: "include all child costs"}, at)
			if err != nil {
				t.Fatal(err)
			}
			var body string
			if err := s.db.QueryRowContext(ctx, "SELECT payload FROM events WHERE seq=?", d.Seq).Scan(&body); err != nil {
				t.Fatal(err)
			}
			child, err := s.StartAdvisor(ctx, owner, d.Seq, "decision", body, at)
			if err != nil {
				t.Fatal(err)
			}
			review := Usage{Input: 47, CachedInput: 13, Output: 17}
			result := fmt.Sprintf(`{"request_id":%d,"verdict":"redirect","instruction":"retain root ownership"}`, d.Seq)
			recordUsage(t, s, child.ID, review, at)
			if err := s.FinishAdvisor(ctx, child.ID, "succeeded", "", result, review, at); err != nil {
				t.Fatal(err)
			}
			if lane {
				recordUsage(t, s, owner, Usage{Input: 23, CachedInput: 7, Output: 5}, at)
				if err := s.FinishRun(ctx, owner, "succeeded", "", "{}", Usage{Input: 23, CachedInput: 7, Output: 5}, at); err != nil {
					t.Fatal(err)
				}
			}
			recordUsage(t, s, root, Usage{Input: 11, CachedInput: 3, Output: 2}, at)
			if err := s.FinishRun(ctx, root, "succeeded", "", "{}", Usage{Input: 11, CachedInput: 3, Output: 2}, at); err != nil {
				t.Fatal(err)
			}
			checkAdvisorUsageInput(t, s, d, child.ID)
			checkAdvisorUsageTotals(t, s, d, implement, review, at)
		})
	}
}

func checkAdvisorUsageInput(t *testing.T, s *Store, d Decision, childID int64) {
	var goal, task string
	var source, decision int64
	if err := s.db.QueryRow("SELECT goal_id,task_id,source_run,source_decision FROM task_inputs WHERE source_run=?", childID).Scan(&goal, &task, &source, &decision); err != nil || goal != d.Goal || task != d.Task || source != childID || decision != d.Seq {
		t.Fatalf("advisor input owner: %s/%s source=%d decision=%d: %v", goal, task, source, decision, err)
	}
}

func checkAdvisorUsageTotals(t *testing.T, s *Store, d Decision, implement, review Usage, at time.Time) {
	want := UsageRow{ID: d.Goal, Runs: 1, Input: implement.Input + review.Input, Cached: implement.CachedInput + review.CachedInput, Output: implement.Output + review.Output}
	wantUsageRows(t, s, "", []UsageRow{want})
	want.ID = d.Task
	wantUsageRows(t, s, d.Goal, []UsageRow{want, {ID: "b"}, {ID: "goal-review"}})
	wantUsageRows(t, s, LanesGoal, []UsageRow{{ID: LanesTask}})
	rows, err := s.AttemptLedger(context.Background(), at, at.Add(time.Hour))
	if err != nil || len(rows) != 1 {
		t.Fatalf("attempt ledger: %+v %v", rows, err)
	}
	row := rows[0]
	if row.Goal != d.Goal || row.Task != d.Task || row.Attempt != 1 || row.Implement != implement || row.Review != review || row.Other != (Usage{}) || row.Findings != 0 || row.Outcome != "interrupted" {
		t.Fatalf("advisor attempt costs: %+v; want implement=%+v review=%+v", row, implement, review)
	}
}
