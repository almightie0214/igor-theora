package store

import (
	"context"
	"github.com/almightie0214/igor-theora/core/graph"
	"reflect"
	"testing"
	"time"
)

func TestTaskStateWriter(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"ApplyTransitionIsTheOnlyWriter", checkApplyTransitionIsTheOnlyWriter},
		{"ForeignKeysEnforced", checkForeignKeysEnforced},
		{"PauseReasonIsPartOfTransition", checkPauseStateWriter},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkApplyTransitionIsTheOnlyWriter(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	before, _ := s.Task(ctx, ref)
	for _, tr := range []graph.Transition{
		{From: graph.ReadyStatus, To: graph.Done, MergedCommit: "bad"},
		{From: graph.Pending, To: graph.ReadyStatus},
		{From: graph.ReadyStatus, To: graph.Running, Attempt: 7},
	} {
		if err := s.ApplyTransition(ctx, ref, tr, time.Now()); err == nil {
			t.Fatalf("accepted %+v", tr)
		}
		after, err := s.Task(ctx, ref)
		if err != nil || !reflect.DeepEqual(before, after) {
			t.Fatalf("invalid transition changed task: %+v %v", after, err)
		}
	}
	dependent := graph.TaskRef{GoalID: "g", ID: "b"}
	if err := s.ApplyTransition(ctx, dependent, graph.Transition{From: graph.Pending, To: graph.ReadyStatus}, time.Now()); err == nil {
		t.Fatal("accepted unfinished dependencies")
	}
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	running, err := s.RunningTasks(ctx)
	if err != nil || len(running) != 1 || len(running[0].Touches) != 1 {
		t.Fatalf("running tasks: %+v %v", running, err)
	}
	moveTask(t, s, ref, graph.Event{Kind: graph.Reset})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.GateFailed, MaxAttempts: 3})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.NeedsInput, Question: "which?", MaxAttempts: 3})
	moveTask(t, s, ref, graph.Event{Kind: graph.Answer})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.NeedsInput, Question: "main checkout dirty", MaxAttempts: 3})
	moveTask(t, s, ref, graph.Event{Kind: graph.Retry, AllDependenciesDone: true})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "abc123"})
	moveTask(t, s, dependent, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	var stamp string
	if err := s.db.QueryRow("SELECT updated_at FROM tasks WHERE id='a'").Scan(&stamp); err != nil || stamp != "2026-10-05T03:00:00Z" {
		t.Fatalf("UTC timestamp: %s %v", stamp, err)
	}
}

func checkForeignKeysEnforced(t *testing.T) {
	s := newStore(t)
	if err := s.AppendEvent(context.Background(), 999, "note", "{}", time.Now()); err == nil {
		t.Fatal("missing run accepted")
	}
}
