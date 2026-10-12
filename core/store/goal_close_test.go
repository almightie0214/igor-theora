package store

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestGoalCloseRollsBackWriteFailure(t *testing.T) {
	s := newStore(t)
	addTasks(t, s)
	ctx := context.Background()
	before, err := s.Tasks(ctx, "g")
	if err != nil {
		t.Fatal(err)
	}
	// Task a is updated first; failing b must undo a as well.
	_, err = s.db.Exec(`CREATE TRIGGER reject_close BEFORE UPDATE ON tasks WHEN NEW.id='b'
		BEGIN SELECT RAISE(ABORT, 'close write failed'); END`)
	if err != nil {
		t.Fatal(err)
	}
	count, err := s.CloseGoal(ctx, "g", "replaced", "human")
	if err == nil || count != 0 {
		t.Fatalf("write failure: count=%d err=%v", count, err)
	}
	after, err := s.Tasks(ctx, "g")
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("partial close: %+v %v", after, err)
	}
}

func TestGoalCloseRejectsMissingGoalAndBlankReason(t *testing.T) {
	s := newStore(t)
	addTasks(t, s)
	ctx := context.Background()
	if count, err := s.CloseGoal(ctx, "missing", "replaced", "human"); count != 0 || !errors.Is(err, ErrGoalNotFound) {
		t.Fatalf("missing goal: count=%d err=%v", count, err)
	}
	for _, reason := range []string{"", " \t\n"} {
		count, err := s.CloseGoal(ctx, "g", reason, "human")
		var invalid *graph.EventError
		if count != 0 || !errors.As(err, &invalid) || invalid.Rule != "missing_close_reason" {
			t.Fatalf("blank reason: count=%d err=%v", count, err)
		}
	}
	tasks, err := s.Tasks(ctx, "g")
	if err != nil || tasks[0].Status != graph.ReadyStatus || tasks[1].Status != graph.Pending {
		t.Fatalf("invalid input changed tasks: %+v %v", tasks, err)
	}
}

func TestGoalCloseLeavesDoneGoalAndOtherGoalsUnchanged(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "first"})
	ref.ID = "b"
	moveTask(t, s, ref, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "second"})
	ref.ID = "goal-review"
	moveTask(t, s, ref, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	moveTask(t, s, ref, graph.Event{Kind: graph.ReviewPassed, Commit: "second"})
	ctx := context.Background()
	if err := s.AddGoal(ctx, graph.Goal{ID: "other"}, []graph.Task{{GoalID: "other", ID: "t", Status: graph.ReadyStatus}}, nil); err != nil {
		t.Fatal(err)
	}
	before, err := s.Tasks(ctx, "g")
	if err != nil {
		t.Fatal(err)
	}
	count, err := s.CloseGoal(ctx, "g", "finished", "human")
	if err != nil || count != 0 {
		t.Fatalf("done goal: count=%d err=%v", count, err)
	}
	after, err := s.Tasks(ctx, "g")
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("done tasks changed: %+v %v", after, err)
	}
	other, err := s.Task(ctx, graph.TaskRef{GoalID: "other", ID: "t"})
	if err != nil || other.Status != graph.ReadyStatus {
		t.Fatalf("other goal changed: %+v %v", other, err)
	}
}
