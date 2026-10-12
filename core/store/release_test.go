package store

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func assertGoalsFinished(t *testing.T, s *Store, want bool) {
	got, err := s.AllGoalsFinished(context.Background())
	if err != nil || got != want {
		t.Fatalf("AllGoalsFinished = %v, %v; want %v", got, err, want)
	}
}

func TestAllGoalsFinished(t *testing.T) {
	s := newStore(t)
	assertGoalsFinished(t, s, false)
	a := addTasks(t, s)
	b := graph.TaskRef{GoalID: "g", ID: "b"}
	assertGoalsFinished(t, s, false)
	moveTask(t, s, a, graph.Event{Kind: graph.AttemptStarted})
	assertGoalsFinished(t, s, false)
	moveTask(t, s, a, graph.Event{Kind: graph.AttemptMerged, Commit: "a-commit"})
	assertGoalsFinished(t, s, false)
	moveTask(t, s, b, graph.Event{Kind: graph.Close, Reason: "not needed"})
	moveTask(t, s, graph.TaskRef{GoalID: "g", ID: "goal-review"}, graph.Event{Kind: graph.Close, Reason: "not needed"})
	assertGoalsFinished(t, s, true) // done + closed Tasks derive a closed Goal.
	other := addReleaseGoal(t, s, "other")
	assertGoalsFinished(t, s, false)
	moveTask(t, s, other, graph.Event{Kind: graph.AttemptStarted})
	moveTask(t, s, other, graph.Event{Kind: graph.AttemptFailed, Failure: graph.GateFailed, MaxAttempts: 1})
	assertGoalsFinished(t, s, false)
	moveTask(t, s, other, graph.Event{Kind: graph.Close, Reason: "stop"})
	assertGoalsFinished(t, s, true)
	moveTask(t, s, other, graph.Event{Kind: graph.Retry, AllDependenciesDone: true})
	assertGoalsFinished(t, s, false)
	moveTask(t, s, other, graph.Event{Kind: graph.AttemptStarted})
	moveTask(t, s, other, graph.Event{Kind: graph.AttemptMerged, Commit: "other-commit"})
	assertGoalsFinished(t, s, true)
}

func TestAllGoalsFinishedAllClosed(t *testing.T) {
	s := newStore(t)
	a := addTasks(t, s)
	moveTask(t, s, a, graph.Event{Kind: graph.Close, Reason: "stop"})
	moveTask(t, s, graph.TaskRef{GoalID: "g", ID: "b"}, graph.Event{Kind: graph.Close, Reason: "stop"})
	moveTask(t, s, graph.TaskRef{GoalID: "g", ID: "goal-review"}, graph.Event{Kind: graph.Close, Reason: "stop"})
	assertGoalsFinished(t, s, true)
	if _, err := s.LatestMergedTask(context.Background()); !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("closed Tasks selected for release: %v", err)
	}
}

func TestAllGoalsFinishedEmptyGoal(t *testing.T) {
	s := newStore(t)
	if err := s.AddGoal(context.Background(), graph.Goal{ID: "empty"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	assertGoalsFinished(t, s, true) // Same derivation as graph.GoalStatus(nil).
}

func addReleaseGoal(t *testing.T, s *Store, goal string) graph.TaskRef {
	if err := s.AddGoal(context.Background(), graph.Goal{ID: goal, Title: goal}, []graph.Task{
		{GoalID: goal, ID: "a", Title: "task", Status: graph.ReadyStatus, Touches: []string{"core/store"}},
	}, nil); err != nil {
		t.Fatal(err)
	}
	return graph.TaskRef{GoalID: goal, ID: "a"}
}

func assertLatestMergedTask(t *testing.T, s *Store, ref graph.TaskRef) {
	got, err := s.LatestMergedTask(context.Background())
	want, taskErr := s.Task(context.Background(), ref)
	if err != nil || taskErr != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("LatestMergedTask = %+v, %v; want %+v, %v", got, err, want, taskErr)
	}
}

func TestLatestMergedTask(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	if _, err := s.LatestMergedTask(ctx); !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("empty: %v", err)
	}
	a := addTasks(t, s)
	b := graph.TaskRef{GoalID: "g", ID: "b"}
	moveTask(t, s, a, graph.Event{Kind: graph.AttemptStarted})
	moveTask(t, s, a, graph.Event{Kind: graph.AttemptMerged, Commit: "a-commit"})
	if _, err := s.LatestMergedTask(ctx); !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("done without merge run: %v", err)
	}
	actionRun(t, s, a, "merge", "")
	assertLatestMergedTask(t, s, a)
	moveTask(t, s, b, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	moveTask(t, s, b, graph.Event{Kind: graph.AttemptStarted})
	actionRun(t, s, b, "merge", "")
	assertLatestMergedTask(t, s, a) // Running Task is not eligible.
	moveTask(t, s, b, graph.Event{Kind: graph.AttemptMerged, Commit: "b-commit"})
	assertLatestMergedTask(t, s, b)
	for _, stage := range []string{"review", "maestro", "release"} {
		actionRun(t, s, a, stage, "")
	}
	other := addReleaseGoal(t, s, "other")
	actionRun(t, s, other, "merge", "") // Ready Task is not eligible either.
	assertLatestMergedTask(t, s, b)
	moveTask(t, s, other, graph.Event{Kind: graph.AttemptStarted})
	moveTask(t, s, other, graph.Event{Kind: graph.AttemptMerged, Commit: "other-commit"})
	assertLatestMergedTask(t, s, other)
	actionRun(t, s, a, "merge", "") // Identical timestamps; largest run ID wins.
	assertLatestMergedTask(t, s, a)
}

func TestReleaseRunQueriesEmpty(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a := addTasks(t, s)
	if _, err := s.LatestReleaseRun(ctx); !errors.Is(err, ErrRunNotFound) {
		t.Fatalf("empty latest: %v", err)
	}
	if count, err := s.CountReleaseRuns(ctx, a); err != nil || count != 0 {
		t.Fatalf("empty count: %d %v", count, err)
	}
	if runs, err := s.RunningReleaseRuns(ctx); err != nil || len(runs) != 0 {
		t.Fatalf("empty running: %+v %v", runs, err)
	}
}

func TestLatestAndRunningReleaseRuns(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a := addTasks(t, s)
	b := graph.TaskRef{GoalID: "g", ID: "b"}
	other := addReleaseGoal(t, s, "other")
	actionRun(t, s, a, "release", "")
	actionRun(t, s, a, "release", "release_failed")
	at := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	stopped := startReleaseRun(t, s, a, 2, at)
	if err := s.FinishRun(ctx, stopped, "interrupted", graph.Interrupted, "{}", Usage{}, at); err != nil {
		t.Fatal(err)
	}
	first := startReleaseRun(t, s, b, 1, at)
	second := startReleaseRun(t, s, other, 1, at)
	actionRun(t, s, a, "maestro", "")
	latest, err := s.LatestReleaseRun(ctx)
	if err != nil || latest.ID != second || latest.Status != "running" || latest.GoalID != "other" {
		t.Fatalf("latest: %+v %v", latest, err)
	}
	runs, err := s.RunningReleaseRuns(ctx)
	if err != nil || len(runs) != 2 || runs[0].ID != first || runs[1].ID != second {
		t.Fatalf("running: %+v %v", runs, err)
	}
	if err := s.FinishRun(ctx, second, "failed", graph.ProviderUnavailable, "{}", Usage{}, at); err != nil {
		t.Fatal(err)
	}
	latest, err = s.LatestReleaseRun(ctx)
	if err != nil || latest.ID != second || latest.Failure != graph.ProviderUnavailable {
		t.Fatalf("failed latest: %+v %v", latest, err)
	}
}

func TestCountReleaseRuns(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a := addTasks(t, s)
	b := graph.TaskRef{GoalID: "g", ID: "b"}
	other := addReleaseGoal(t, s, "other")
	actionRun(t, s, a, "release", "")
	actionRun(t, s, a, "release", "release_failed")
	startReleaseRun(t, s, a, 2, time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC))
	actionRun(t, s, b, "release", "")
	actionRun(t, s, other, "release", "")
	actionRun(t, s, a, "maestro", "")
	for _, tc := range []struct {
		ref   graph.TaskRef
		count int
	}{{a, 3}, {b, 1}, {other, 1}, {graph.TaskRef{GoalID: "missing", ID: "a"}, 0}} {
		if count, err := s.CountReleaseRuns(ctx, tc.ref); err != nil || count != tc.count {
			t.Fatalf("count for %+v: %d %v", tc.ref, count, err)
		}
	}
}

func startReleaseRun(t *testing.T, s *Store, ref graph.TaskRef, attempt int, at time.Time) int64 {
	id, err := s.StartRun(context.Background(), Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: attempt, Round: 1, Stage: "release", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestGoalIDsWithPrefix(t *testing.T) {
	s := newStore(t)
	for _, id := range []string{"fix-42-3", "fix-420-1", "other", "fix-42-1"} {
		addReleaseGoal(t, s, id)
	}
	for _, tc := range []struct {
		prefix string
		want   []string
	}{
		{"fix-42-", []string{"fix-42-1", "fix-42-3"}},
		{"", []string{"fix-42-1", "fix-42-3", "fix-420-1", "other"}},
		{"FIX-42-", nil}, {"fix-42-%", nil}, {"fix-42-_", nil}, {"' OR 1=1 --", nil},
	} {
		got, err := s.GoalIDsWithPrefix(context.Background(), tc.prefix)
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("prefix %q: %v %v, want %v", tc.prefix, got, err, tc.want)
		}
	}
}

func TestReleaseFailureDoesNotChangeTask(t *testing.T) {
	s := newStore(t)
	ref := addReleaseGoal(t, s, "g")
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	before := moveTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "commit"})
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	id := startReleaseRun(t, s, ref, before.Attempt, at)
	ctx := context.Background()
	if err := s.FinishRun(ctx, id, "failed", "release_typo", "{}", Usage{}, at); err == nil {
		t.Fatal("unknown failure accepted")
	}
	if err := s.FinishRun(ctx, id, "failed", "release_failed", "{}", Usage{}, at); err != nil {
		t.Fatal(err)
	}
	after, err := s.Task(ctx, ref)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("release failure changed Task: %+v %v", after, err)
	}
	run, err := s.LatestReleaseRun(ctx)
	if err != nil || run.Status != "failed" || run.Failure != "release_failed" {
		t.Fatalf("release failure not stored: %+v %v", run, err)
	}
}

func TestReleaseQueriesCanceled(t *testing.T) {
	s := newStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.AllGoalsFinished(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("AllGoalsFinished: %v", err)
	}
	if _, err := s.LatestMergedTask(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("LatestMergedTask: %v", err)
	}
	if _, err := s.LatestReleaseRun(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("LatestReleaseRun: %v", err)
	}
	if _, err := s.CountReleaseRuns(ctx, graph.TaskRef{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("CountReleaseRuns: %v", err)
	}
	if _, err := s.GoalIDsWithPrefix(ctx, "fix-42-"); !errors.Is(err, context.Canceled) {
		t.Fatalf("GoalIDsWithPrefix: %v", err)
	}
	if _, err := s.RunningReleaseRuns(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("RunningReleaseRuns: %v", err)
	}
}
