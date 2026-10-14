package store

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestAddGoalRejectsLifecycleFieldsAtomically(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*graph.Task)
		cause  string
	}{
		{"running", func(task *graph.Task) { task.Status = graph.Running }, "status"},
		{"done", func(task *graph.Task) { task.Status = graph.Done }, "status"},
		{"blocked", func(task *graph.Task) { task.Status = graph.Blocked }, "status"},
		{"empty status", func(task *graph.Task) { task.Status = "" }, "status"},
		{"unknown status", func(task *graph.Task) { task.Status = "unknown" }, "status"},
		{"positive attempt", func(task *graph.Task) { task.Attempt = 1 }, "attempt"},
		{"negative attempt", func(task *graph.Task) { task.Attempt = -1 }, "attempt"},
		{"blocked reason", func(task *graph.Task) { task.BlockedReason = "gate_failed" }, "blocked reason"},
		{"merged commit", func(task *graph.Task) { task.MergedCommit = "commit" }, "merged commit"},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := newStore(t)
			bad := graph.Task{GoalID: "g", ID: "b", Status: graph.Pending}
			test.change(&bad)
			err := s.AddGoal(context.Background(), graph.Goal{ID: "g"}, []graph.Task{
				{GoalID: "g", ID: "a", Status: graph.ReadyStatus}, bad,
			}, nil)
			if err == nil || !strings.Contains(err.Error(), test.cause) {
				t.Fatalf("error = %v; want cause %q", err, test.cause)
			}
			for _, table := range []string{"goals", "tasks"} {
				var count int
				// Only the reserved briefing, watch, design and retro Goals and Tasks may remain.
				if err := s.db.QueryRow("SELECT count(*) FROM " + table).Scan(&count); err != nil || count != 4 {
					t.Fatalf("partial %s: count %d, %v", table, count, err)
				}
			}
		})
	}
}

func TestTaskOptionalTextUsesNull(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	var count int
	if err := s.db.QueryRow("SELECT count(*) FROM tasks WHERE blocked_reason IS NULL AND merged_commit IS NULL").Scan(&count); err != nil || count != 3 {
		t.Fatalf("new task null fields: count %d, %v", count, err)
	}
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.GateFailed, MaxAttempts: 1})
	var reason string
	if err := s.db.QueryRow("SELECT blocked_reason FROM tasks WHERE goal_id=? AND id=?", ref.GoalID, ref.ID).Scan(&reason); err != nil || reason != "gate_failed" {
		t.Fatalf("blocked reason: %q, %v", reason, err)
	}
	moveTask(t, s, ref, graph.Event{Kind: graph.Retry, AllDependenciesDone: true})
	var cleared bool
	if err := s.db.QueryRow("SELECT blocked_reason IS NULL AND merged_commit IS NULL FROM tasks WHERE goal_id=? AND id=?", ref.GoalID, ref.ID).Scan(&cleared); err != nil || !cleared {
		t.Fatalf("retry null fields: %v, %v", cleared, err)
	}
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "commit"})
	var commit string
	if err := s.db.QueryRow("SELECT merged_commit FROM tasks WHERE goal_id=? AND id=?", ref.GoalID, ref.ID).Scan(&commit); err != nil || commit != "commit" {
		t.Fatalf("merged commit: %q, %v", commit, err)
	}
}

func TestRunOptionalTextUsesNull(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	at := time.Date(2026, 10, 5, 1, 0, 0, 0, time.UTC)
	id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Stage: "prepare", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	var empty bool
	err = s.db.QueryRow(`SELECT failure IS NULL AND finished_at IS NULL AND result IS NULL
		AND worktree IS NULL AND base_commit IS NULL AND candidate_commit IS NULL AND merged_commit IS NULL
		FROM runs WHERE id=?`, id).Scan(&empty)
	if err != nil || !empty {
		t.Fatalf("open run null fields: %v, %v", empty, err)
	}
	if err := s.FinishRun(ctx, id, "succeeded", "", "", Usage{}, at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	err = s.db.QueryRow("SELECT failure IS NULL AND result IS NULL AND finished_at IS NOT NULL FROM runs WHERE id=?", id).Scan(&empty)
	if err != nil || !empty {
		t.Fatalf("finished run null fields: %v, %v", empty, err)
	}
	got, err := s.LastRun(ctx, ref, "prepare")
	if err != nil || got.Failure != "" || got.Result != "" || got.Worktree != "" || got.BaseCommit != "" || got.CandidateCommit != "" || got.MergedCommit != "" {
		t.Fatalf("null round trip: %+v, %v", got, err)
	}
}

func TestStartRunRejectsZeroTime(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Stage: "prepare"})
	if err == nil || id != 0 || !strings.Contains(err.Error(), "start time") {
		t.Fatalf("zero time: id %d, error %v", id, err)
	}
	runs, err := s.Runs(ctx, ref, nil)
	if err != nil || len(runs) != 0 {
		t.Fatalf("rejected run stored: %+v, %v", runs, err)
	}
}
