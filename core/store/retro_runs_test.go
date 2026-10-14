package store

import (
	"context"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestRetroFlakeCandidate(t *testing.T) {
	s := newStore(t)
	retroTaskRow(t, s, "g", "t", "done", 1, `["x"]`)
	retroTaskRow(t, s, "h", "t", "done", 2, `["y"]`)
	retroTaskRow(t, s, "theora-custom", "t", "done", 3, `[]`)
	gate := func(goal, base, commit, status string, failure graph.Failure, attempt, round, start int, result string) int64 {
		return retroRunRow(t, s, Run{GoalID: goal, TaskID: "t", Stage: "gate", BaseCommit: base, CandidateCommit: commit, Attempt: attempt, Round: round, Status: status, Failure: failure, StartedAt: retroAt(start), FinishedAt: retroAt(start + 1), Result: result})
	}
	failure := `{"output":"--- FAIL: TestRepeated (0.00s)\n    --- FAIL: TestRepeated/sub (0.00s)\n--- FAIL: TestOneGoal (0.00s)\n--- FAIL: TestRepeated (0.00s)"}`
	flaky := gate("g", "base", "same", "failed", graph.GateFailed, 1, 1, 10, failure)
	// Success outside the window still supports the selected failure.
	gate("g", "base", "same", "succeeded", "", 1, 2, -10, "")
	gate("g", "base", "same", "failed", graph.LineBudgetExceeded, 1, 3, 20, "")
	gate("g", "base", "other", "failed", graph.GateFailed, 1, 4, 30, "")
	gate("g", "different", "same", "failed", graph.GateFailed, 1, 5, 40, "")
	// This successful candidate is reused across rounds for the merge wait.
	reused := gate("g", "base", "merged", "succeeded", "", 2, 1, 50, "")
	merge := retroRunRow(t, s, Run{GoalID: "g", TaskID: "t", Stage: "merge", Attempt: 2, Round: 2, CandidateCommit: "merged", StartedAt: retroAt(80), FinishedAt: retroAt(100)})
	// Same second as merge: ID, not timestamps, makes these merged-tree gates.
	merged := gate("g", "base", "same", "failed", graph.GateFailed, 2, 2, 80, `{"output":"--- FAIL: TestMergedOnly (0.00s)"}`)
	gate("g", "base", "merged", "succeeded", "", 2, 2, 80, "")
	// A failed candidate cannot borrow a successful merged-tree gate.
	gate("g", "base", "merged-only", "failed", graph.GateFailed, 3, 1, 110, "")
	retroRunRow(t, s, Run{GoalID: "g", TaskID: "t", Stage: "merge", Attempt: 3, Round: 1, Status: "failed", Failure: graph.MergeConflict, StartedAt: retroAt(120)})
	gate("g", "base", "merged-only", "succeeded", "", 3, 1, 120, "")
	// Same second but smaller ID than merge: still a candidate.
	second := gate("h", "base", "same", "failed", graph.GateFailed, 1, 1, 130, `{"output":"--- FAIL: TestRepeated (0.00s)\n--- FAIL: TestRepeated/sub (0.00s)\n--- FAIL: TestMergedOnly (0.00s)"}`)
	retroRunRow(t, s, Run{GoalID: "h", TaskID: "t", Stage: "merge", Attempt: 1, Round: 1, Status: "failed", Failure: graph.MergedGateFailed, StartedAt: retroAt(130)})
	gate("h", "base", "same", "succeeded", "", 1, 2, 140, "")
	// The same commit in a different Task is not supporting evidence.
	gate("h", "base", "other", "succeeded", "", 1, 3, 150, "")
	gate("theora-custom", "base", "same", "failed", graph.GateFailed, 1, 1, 160, failure)
	retroRunRow(t, s, Run{GoalID: "theora-custom", TaskID: "t", Stage: "merge", Status: "failed", Failure: graph.MergeRaced, StartedAt: retroAt(170)})
	// Without a successful candidate match this merge is omitted from the median.
	retroRunRow(t, s, Run{GoalID: "h", TaskID: "t", Stage: "merge", Attempt: 9, Round: 9, CandidateCommit: "missing", StartedAt: retroAt(180)})
	m := retroRead(t, s)
	retroValue(t, m, "gate_flaky", 2)
	retroIDs(t, m, "gate_flaky", flaky, second)
	retroValue(t, m, "test_failed_goals@TestRepeated", 2)
	retroValue(t, m, "test_failed_goals@TestRepeated/sub", 2)
	retroIDs(t, m, "test_failed_goals@TestRepeated", flaky, second)
	retroValue(t, m, "test_failed_goals@TestMergedOnly", 2)
	retroIDs(t, m, "test_failed_goals@TestMergedOnly", merged, second)
	if _, ok := m.Values["test_failed_goals@TestOneGoal"]; ok {
		t.Fatal("single-Goal test failure included")
	}
	retroValue(t, m, "merge_wait_min.p50", 29)
	retroIDs(t, m, "merge_wait_min.p50", reused, merge)
	for _, failure := range []string{"merge_conflict", "merged_gate_failed", "merge_raced"} {
		retroValue(t, m, "merge_failed@"+failure, 1)
	}
}

func TestRetroAuxFailures(t *testing.T) {
	s := newStore(t)
	retroTaskRow(t, s, "theora-custom", "t", "blocked", 1, `[]`)
	for _, stage := range []string{"curate", "design", "watch", "brief", "goal_review", "maestro", "implement"} {
		retroRunRow(t, s, Run{GoalID: "theora-custom", TaskID: "t", Stage: stage, Status: "failed", Failure: graph.InternalError, StartedAt: retroAt(10), Usage: Usage{Input: 1000000, CachedInput: 500000, Output: 200000}})
		retroRunRow(t, s, Run{GoalID: "theora-custom", TaskID: "t", Stage: stage, Status: "interrupted", Failure: graph.Interrupted, StartedAt: retroAt(20), Usage: Usage{Input: 2000000, CachedInput: 2000000, Output: 300000}})
		// End time is irrelevant: these starts lie outside the window.
		retroRunRow(t, s, Run{GoalID: "theora-custom", TaskID: "t", Stage: stage, Status: "failed", Failure: graph.InternalError, StartedAt: retroAt(-10), FinishedAt: retroAt(10), Usage: Usage{Input: 9000000}})
		retroRunRow(t, s, Run{GoalID: "theora-custom", TaskID: "t", Stage: stage, Status: "failed", Failure: graph.InternalError, StartedAt: retroAt(600)})
	}
	retroRunRow(t, s, Run{GoalID: "theora-custom", TaskID: "t", Stage: "capture", Status: "running", StartedAt: retroAt(0)})
	m := retroRead(t, s)
	for _, stage := range []string{"curate", "design", "watch", "brief", "goal_review", "maestro", "implement"} {
		if stage != "implement" {
			retroValue(t, m, "aux_failed@"+stage, 1)
		}
		retroValue(t, m, "interrupted@"+stage, 1)
		retroValue(t, m, "tokens_m@"+stage, 3.5)
		retroValue(t, m, "cached_pct@"+stage, 83.33)
	}
	for _, key := range []string{"aux_failed@implement", "aux_failed@capture", "task_wall_h@theora-custom/t", "ready_wait_min@theora-custom/t"} {
		if _, ok := m.Values[key]; ok {
			t.Errorf("unexpected %s", key)
		}
	}
	retroValue(t, m, "cached_pct@capture", 0)
	retroValue(t, m, "tokens_m@capture", 0)
}

func TestRetroMetricsErrors(t *testing.T) {
	s := newStore(t)
	for _, until := range []int{0, -1} {
		if _, err := s.RetroMetrics(context.Background(), retroAt(0), retroAt(until), nil); err == nil {
			t.Fatal("accepted invalid window")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.RetroMetrics(ctx, retroAt(0), retroAt(10), nil); err == nil {
		t.Fatal("ignored cancellation")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RetroMetrics(context.Background(), retroAt(0), retroAt(10), nil); err == nil {
		t.Fatal("ignored database error")
	}
}
