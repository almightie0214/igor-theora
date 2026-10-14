package store

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func ledgerAt(seconds int) time.Time {
	return time.Date(2026, 10, 14, 0, 0, 0, 0, time.UTC).Add(time.Duration(seconds) * time.Second)
}

func ledgerRun(t *testing.T, s *Store, r Run) int64 {
	id := retroRunRow(t, s, r)
	if _, err := s.db.Exec("UPDATE runs SET model=? WHERE id=?", r.Model, id); err != nil {
		t.Fatal(err)
	}
	return id
}

func ledgerRead(t *testing.T, s *Store, since, until time.Time) []AttemptRow {
	rows, err := s.AttemptLedger(context.Background(), since, until)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func TestAttemptLedgerRows(t *testing.T) {
	t.Run("merged costs and current features", checkAttemptMerged)
	t.Run("outcomes and unfinished runs", checkAttemptOutcomes)
	t.Run("window and reserved goals", checkAttemptWindow)
}

func checkAttemptMerged(t *testing.T) {
	s := newStore(t)
	retroTaskRow(t, s, "g", "work", "done", 1, `["core/a","core/b"]`)
	retroTaskRow(t, s, "g", "dep", "done", 2, `[]`)
	retroTaskRow(t, s, "external", "dep", "done", 3, `[]`)
	for _, query := range []string{
		`UPDATE goals SET seq=7 WHERE id='g'`,
		`UPDATE tasks SET spec='한글🙂abc',allowed='["core/**"]',seq=9 WHERE goal_id='g' AND id='work'`,
		`INSERT INTO task_edges VALUES('g','g','dep','work')`,
		`INSERT INTO task_edges VALUES('g','external','dep','work')`,
	} {
		if _, err := s.db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	for _, r := range []Run{
		{Stage: "prepare", StartedAt: ledgerAt(0), FinishedAt: ledgerAt(6), Usage: Usage{Input: 10, CachedInput: 2, Output: 1}},
		{Stage: "implement", Round: 1, Model: "A", StartedAt: ledgerAt(6), FinishedAt: ledgerAt(25), Usage: Usage{Input: 100, CachedInput: 40, Output: 5}},
		{Stage: "review", Round: 1, Status: "failed", Failure: graph.ReviewRejected, Result: `{"findings":[{},{}]}`, StartedAt: ledgerAt(25), FinishedAt: ledgerAt(36), Usage: Usage{Input: 50, CachedInput: 20, Output: 3}},
		{Stage: "implement", Round: 2, Model: "B", StartedAt: ledgerAt(36), FinishedAt: ledgerAt(50), Usage: Usage{Input: 200, CachedInput: 60, Output: 8}},
		{Stage: "implement", Round: 2, Model: "A", StartedAt: ledgerAt(50), FinishedAt: ledgerAt(55)},
		{Stage: "implement", Round: 2, StartedAt: ledgerAt(55), FinishedAt: ledgerAt(60)},
		{Stage: "review", Round: 2, Result: `{"verdict":"pass","findings":[]}`, StartedAt: ledgerAt(60), FinishedAt: ledgerAt(70), Usage: Usage{Input: 70, CachedInput: 30, Output: 4}},
		{Stage: "gate", StartedAt: ledgerAt(70), FinishedAt: ledgerAt(96), Usage: Usage{Input: 20, CachedInput: 3, Output: 2}},
		// This larger ID ends earlier; MAX(finished_at), not last ID, wins.
		{Stage: "merge", StartedAt: ledgerAt(90), FinishedAt: ledgerAt(95), Usage: Usage{Input: 30, CachedInput: 4, Output: 3}},
	} {
		r.GoalID, r.TaskID, r.Attempt = "g", "work", 1
		ledgerRun(t, s, r)
	}
	rows := ledgerRead(t, s, ledgerAt(0), ledgerAt(300))
	want := AttemptRow{Goal: "g", Task: "work", GoalSeq: 7, TaskSeq: 9, Attempt: 1, Execution: 1, Finished: true, Models: []string{"A", "B"}, Rounds: 2,
		Outcome: "merged", Findings: 2, Rejected: 1, Implement: Usage{Input: 300, CachedInput: 100, Output: 13},
		Review: Usage{Input: 120, CachedInput: 50, Output: 7}, Other: Usage{Input: 60, CachedInput: 9, Output: 6},
		ImplementMin: 0.7, ReviewMin: 0.4, GateMin: 0.4, WallMin: 1.6,
		SpecChars: 6, Touches: 2, Allowed: 1, Deps: 2, FirstRun: ledgerAt(0), LastRun: ledgerAt(96)}
	if !reflect.DeepEqual(rows, []AttemptRow{want}) {
		t.Fatalf("got %+v; want %+v", rows, want)
	}
}

func checkAttemptOutcomes(t *testing.T) {
	for _, tc := range []struct {
		name, taskStatus, want string
		current, attempt       int
		runs                   []Run
	}{
		{"budget", "blocked", "budget_exhausted", 1, 1, []Run{{Stage: "review", Status: "failed", Failure: graph.ReviewRejected}, {Stage: "implement", Status: "failed", Failure: graph.BudgetExhausted}}},
		{"last failed", "running", "gate_failed", 1, 1, []Run{{Stage: "review", Status: "failed", Failure: graph.ReviewRejected}, {Stage: "gate", Status: "failed", Failure: graph.GateFailed}, {Stage: "capture"}}},
		{"running", "running", "open", 1, 1, []Run{{Stage: "implement", Round: 3, Status: "running"}}},
		{"ready", "ready", "open", 1, 1, []Run{{Stage: "gate", Status: "running"}}},
		{"older", "running", "interrupted", 2, 1, []Run{{Stage: "implement", Status: "interrupted", Failure: graph.Interrupted}}},
		{"blocked", "blocked", "interrupted", 1, 1, []Run{{Stage: "implement", Status: "interrupted", Failure: graph.Interrupted}}},
		{"goal pass", "done", "merged", 0, 0, []Run{{Stage: "goal_review", Result: `{"verdict":"pass"}`}}},
		{"goal fix", "ready", "open", 0, 0, []Run{{Stage: "goal_review", Result: `{"verdict":"changes_requested","needs":"fix","findings":[{}]}`}}},
		{"merged precedence", "blocked", "merged", 1, 1, []Run{{Stage: "merge"}, {Stage: "gate", Status: "failed", Failure: graph.GateFailed}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newStore(t)
			retroTaskRow(t, s, "g", "work", tc.taskStatus, 1, `[]`)
			if _, err := s.db.Exec("UPDATE tasks SET attempt=?", tc.current); err != nil {
				t.Fatal(err)
			}
			for _, r := range tc.runs {
				r.GoalID, r.TaskID, r.Attempt, r.StartedAt = "g", "work", tc.attempt, ledgerAt(12)
				ledgerRun(t, s, r)
			}
			rows := ledgerRead(t, s, ledgerAt(0), ledgerAt(85))
			if len(rows) != 1 || rows[0].Outcome != tc.want || rows[0].Findings != 0 {
				t.Fatalf("rows %+v; want %s", rows, tc.want)
			}
			if tc.name == "running" && (rows[0].ImplementMin != 1.2 || rows[0].WallMin != 1.2 || rows[0].LastRun != ledgerAt(85) || rows[0].Rounds != 3) {
				t.Fatalf("unfinished implement: %+v", rows[0])
			}
			if tc.name == "ready" && (rows[0].GateMin != 1.2 || rows[0].WallMin != 1.2) {
				t.Fatalf("unfinished gate: %+v", rows[0])
			}
		})
	}
}

func checkAttemptWindow(t *testing.T) {
	s := newStore(t)
	retroTaskRow(t, s, "g", "work", "done", 1, `[]`)
	// Deliberately create in the opposite order to first-start sorting.
	for _, tc := range []struct{ attempt, start int }{{3, 120}, {2, 0}, {1, 60}, {1, -1}, {4, 121}} {
		ledgerRun(t, s, Run{GoalID: "g", TaskID: "work", Attempt: tc.attempt, Stage: "merge", StartedAt: ledgerAt(tc.start)})
	}
	seedWatchTask(t, s)
	for _, goal := range []string{"theora-briefer", "theora-babysitter", "theora-designer", "theora-retro"} {
		// Reserved tasks already exist in Open's schema initialization.
		var task string
		if err := s.db.QueryRow("SELECT id FROM tasks WHERE goal_id=? LIMIT 1", goal).Scan(&task); err != nil {
			t.Fatal(err)
		}
		id := ledgerRun(t, s, Run{GoalID: goal, TaskID: task, Stage: "watch", StartedAt: ledgerAt(30), Usage: Usage{Input: 999999}})
		if err := s.AppendEvent(context.Background(), id, "note", `{"watch_of":1}`, ledgerAt(30)); err != nil {
			t.Fatal(err)
		}
	}
	rows := ledgerRead(t, s, ledgerAt(0), ledgerAt(120))
	if len(rows) != 2 || rows[0].Attempt != 2 || rows[1].Attempt != 3 || rows[0].Other != (Usage{}) || rows[1].Other != (Usage{}) {
		t.Fatalf("window/sort/reserved rows: %+v", rows)
	}
	if rows := ledgerRead(t, s, ledgerAt(200), ledgerAt(300)); rows == nil || len(rows) != 0 {
		t.Fatalf("empty rows: %+v", rows)
	}
}

func TestAttemptLedgerCompareRows(t *testing.T) {
	for _, tc := range []struct {
		name, meta, want string
		runs             []Run
	}{
		{"compare pass", `{"source":"original/work","arm":"a"}`, "passed", []Run{{Stage: "review", Status: "failed", Failure: graph.ReviewRejected}, {Stage: "review"}}},
		{"last review fails", `{"source":"original/work","arm":"b"}`, "review_rejected", []Run{{Stage: "review"}, {Stage: "review", Status: "failed", Failure: graph.ReviewRejected}}},
		{"last review running", `{"source":"original/work","arm":"b"}`, "open", []Run{{Stage: "review"}, {Stage: "review", Status: "running"}}},
		{"last review interrupted", `{"source":"original/work","arm":"b"}`, "open", []Run{{Stage: "review"}, {Stage: "review", Status: "interrupted", Failure: graph.Interrupted}}},
		{"pass precedes merge rule", `{"source":"original/work","arm":"a"}`, "passed", []Run{{Stage: "review"}, {Stage: "merge"}}},
		{"compare no review", `{"source":"original/work","arm":"a"}`, "gate_failed", []Run{{Stage: "gate", Status: "failed", Failure: graph.GateFailed}}},
		{"ordinary merged", "", "merged", []Run{{Stage: "review"}, {Stage: "merge"}}},
		{"ordinary reviewed", "", "open", []Run{{Stage: "review"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newStore(t)
			retroTaskRow(t, s, "theora-compare-x", "work", "running", 1, `[]`)
			if _, err := s.db.Exec("UPDATE tasks SET compare=?,attempt=1 WHERE goal_id='theora-compare-x'", tc.meta); err != nil {
				t.Fatal(err)
			}
			for i, r := range tc.runs {
				r.GoalID, r.TaskID, r.Attempt = "theora-compare-x", "work", 1
				r.StartedAt, r.FinishedAt = ledgerAt(i*60), ledgerAt((i+1)*60)
				ledgerRun(t, s, r)
			}
			rows := ledgerRead(t, s, ledgerAt(0), ledgerAt(300))
			if len(rows) != 1 || rows[0].Outcome != tc.want {
				t.Fatalf("rows: %+v; want %s", rows, tc.want)
			}
			if tc.meta == "" {
				if rows[0].Source != "" || rows[0].Arm != "" {
					t.Fatalf("ordinary labels: %+v", rows[0])
				}
			} else {
				var labels struct{ Source, Arm string }
				if err := json.Unmarshal([]byte(tc.meta), &labels); err != nil {
					t.Fatal(err)
				}
				if rows[0].Source != labels.Source || rows[0].Arm != labels.Arm {
					t.Fatalf("compare labels: %+v", rows[0])
				}
			}
			data, err := json.Marshal(rows)
			if err != nil {
				t.Fatal(err)
			}
			var decoded []AttemptRow
			if err := json.Unmarshal(data, &decoded); err != nil || !reflect.DeepEqual(rows, decoded) {
				t.Fatalf("JSON round trip: %+v %v", decoded, err)
			}
		})
	}
}

func TestAttemptLedgerSplitsExecutions(t *testing.T) {
	for _, tc := range []struct {
		name      string
		first     []Run
		count     int
		outcome   string
		questions int
	}{
		{"retry", []Run{{Stage: "prepare"}, {Stage: "implement", Round: 2, Status: "failed", Failure: graph.GateFailed, Usage: Usage{Input: 100, Output: 10}}}, 2, "gate_failed", 0},
		{"interrupted prepare", []Run{{Stage: "prepare", Status: "interrupted", Failure: graph.Interrupted}}, 1, "merged", 0},
		{"failed prepare", []Run{{Stage: "prepare", Status: "failed", Failure: graph.InternalError}}, 2, "internal_error", 0},
		{"answer", []Run{{Stage: "prepare"}, {Stage: "implement", Round: 1, Status: "failed", Failure: graph.NeedsInput}}, 1, "merged", 1},
		{"ordinary", nil, 1, "merged", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newStore(t)
			retroTaskRow(t, s, "g", "work", "done", 1, `[]`)
			if _, err := s.db.Exec("UPDATE tasks SET attempt=1"); err != nil {
				t.Fatal(err)
			}
			runs := append([]Run{}, tc.first...)
			if tc.name != "answer" {
				runs = append(runs, Run{Stage: "prepare"})
			}
			runs = append(runs, Run{Stage: "implement", Round: 1, Usage: Usage{Input: 200, Output: 20}}, Run{Stage: "capture"}, Run{Stage: "gate"}, Run{Stage: "review"}, Run{Stage: "merge"})
			var question int64
			for i, r := range runs {
				r.GoalID, r.TaskID, r.Attempt = "g", "work", 1
				r.StartedAt, r.FinishedAt = ledgerAt(i*60), ledgerAt((i+1)*60)
				id := ledgerRun(t, s, r)
				if tc.name == "answer" && i == 2 {
					data, err := json.Marshal(map[string]int64{"continued_from": question})
					if err != nil {
						t.Fatal(err)
					}
					if err := s.AppendEvent(context.Background(), id, "note", string(data), r.StartedAt); err != nil {
						t.Fatal(err)
					}
				}
				if r.Failure == graph.NeedsInput {
					question = id
				}
			}
			rows := ledgerRead(t, s, ledgerAt(0), ledgerAt(600))
			ledgerEqual(t, len(rows), tc.count)
			ledgerEqual(t, []any{rows[0].Execution, rows[0].Outcome}, []any{1, tc.outcome})
			last := rows[len(rows)-1]
			ledgerEqual(t, []any{last.Execution, last.Outcome, last.Rounds, last.Questions, last.Finished}, []any{tc.count, "merged", 1, tc.questions, true})
			if tc.count == 2 {
				ledgerEqual(t, []any{last.Implement.Input, last.WallMin, rows[0].WallMin}, []any{200, 6.0, float64(len(tc.first))})
			}
			if tc.name == "retry" {
				ledgerEqual(t, []any{rows[0].Implement.Input, rows[0].Implement.Output, rows[0].Finished}, []any{100, 10, true})
			}
			if tc.name == "failed prepare" {
				ledgerEqual(t, []any{rows[0].Rounds, rows[0].Implement}, []any{0, Usage{}})
			}
			if tc.count == 1 {
				ledgerEqual(t, []any{last.FirstRun, last.WallMin}, []any{ledgerAt(0), float64(len(runs))})
			}
		})
	}
	t.Run("finished", checkExecutionFinished)
}

func ledgerEqual(t *testing.T, got, want any) {
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v; want %+v", got, want)
	}
}

func checkExecutionFinished(t *testing.T) {
	for _, status := range []string{"running", "ready", "pending", "blocked", "done"} {
		t.Run(status, func(t *testing.T) {
			s := newStore(t)
			retroTaskRow(t, s, "g", "work", status, 1, `[]`)
			if _, err := s.db.Exec("UPDATE tasks SET attempt=2"); err != nil {
				t.Fatal(err)
			}
			for i, r := range []Run{
				{Attempt: 1, Stage: "implement", Status: "failed", Failure: graph.GateFailed},
				{Attempt: 2, Stage: "prepare"},
				{Attempt: 2, Stage: "implement", Status: "failed", Failure: graph.NeedsInput},
				{Attempt: 2, Stage: "prepare"},
				{Attempt: 2, Stage: "review", Status: "failed", Failure: graph.ReviewRejected},
				{Attempt: 2, Stage: "implement", Round: 2, Status: "running"},
			} {
				r.GoalID, r.TaskID, r.StartedAt = "g", "work", ledgerAt(i*60)
				ledgerRun(t, s, r)
			}
			rows := ledgerRead(t, s, ledgerAt(0), ledgerAt(600))
			finished := status == "blocked" || status == "done"
			if len(rows) != 3 || !rows[0].Finished || !rows[1].Finished || rows[2].Finished != finished || rows[2].Outcome != "review_rejected" {
				t.Fatalf("finished: %+v", rows)
			}
		})
	}
	s := newStore(t)
	retroTaskRow(t, s, "g", "work", "blocked", 1, `[]`)
	if _, err := s.db.Exec("UPDATE tasks SET attempt=1"); err != nil {
		t.Fatal(err)
	}
	ledgerRun(t, s, Run{GoalID: "g", TaskID: "work", Attempt: 1, Stage: "implement", Status: "failed", Failure: graph.NeedsInput})
	rows := ledgerRead(t, s, ledgerAt(0), ledgerAt(600))
	if len(rows) != 1 || !rows[0].Finished || rows[0].Questions != 1 || rows[0].Outcome != "needs_input" {
		t.Fatalf("blocked: %+v", rows)
	}
}

func TestAttemptLedgerErrors(t *testing.T) {
	s := newStore(t)
	if _, err := s.AttemptLedger(context.Background(), ledgerAt(2), ledgerAt(1)); err == nil {
		t.Fatal("accepted reversed window")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.AttemptLedger(ctx, ledgerAt(0), ledgerAt(1)); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
	retroTaskRow(t, s, "g", "work", "done", 1, `[]`)
	ledgerRun(t, s, Run{GoalID: "g", TaskID: "work", Attempt: 1, Stage: "review", Result: `not json`, StartedAt: ledgerAt(0)})
	if _, err := s.AttemptLedger(context.Background(), ledgerAt(0), ledgerAt(1)); err == nil {
		t.Fatal("accepted malformed review result")
	}
}
