package store

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func checkExecutionParentReset(t *testing.T) {
	s, _ := newExecutionStore(t)
	ctx := context.Background()
	addExecutionGoal(t, s, 2)
	generation := executionCommand(t, s, 0, "project", "start", "")
	if _, err := s.SetExecutionAutoStart(ctx, true, generation); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("UPDATE tasks SET status='paused',attempt=2 WHERE id='T-1'"); err != nil {
		t.Fatal(err)
	}
	before, err := s.Tasks(ctx, "G-1")
	if err != nil {
		t.Fatal(err)
	}
	order := executionState(t, s, "G-1", "T-1").FirstRequestOrder
	generation, err = s.ResetExecution(ctx)
	if err != nil || generation != 3 {
		t.Fatal(generation, err)
	}
	checkExecutionReset(t, s, before, order)
}

func checkExecutionParentResetRollback(t *testing.T) {
	s, _ := newExecutionStore(t)
	ctx := context.Background()
	ref := runningResetTask(t, s)
	before := executionState(t, s, ref.GoalID, ref.ID)
	if _, err := s.db.Exec("CREATE TRIGGER stop_reset BEFORE UPDATE OF auto_start ON run_control BEGIN SELECT RAISE(ABORT,'reset failure'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ResetExecution(ctx); err == nil {
		t.Fatal("reset ignored storage failure")
	}
	checkFailedExecutionReset(t, s, ref, before)
	if _, err := s.db.Exec("DROP TRIGGER stop_reset"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ResetExecution(ctx); err != nil {
		t.Fatal(err)
	}
	state := executionState(t, s, ref.GoalID, ref.ID)
	g, err := s.Goal(ctx, ref.GoalID)
	if err != nil || g.Stopped || state.Selected {
		t.Fatal("manual cold start left task selected", g, state, err)
	}
	task, err := s.Task(ctx, ref)
	if err != nil || task.Status != graph.Running || task.Attempt != 1 {
		t.Fatal("manual cold start left task running", task, err)
	}
}

func checkFailedExecutionReset(t *testing.T, s *Store, ref graph.TaskRef, before TaskExecution) {
	ctx := context.Background()
	if state := executionState(t, s, ref.GoalID, ref.ID); state != before {
		t.Fatal("failed reset changed selection", state, before)
	}
	task, err := s.Task(ctx, ref)
	if err != nil || task.Status != graph.Running || task.Attempt != 1 {
		t.Fatal("failed reset changed task lifecycle", task, err)
	}
	g, err := s.Goal(ctx, ref.GoalID)
	if err != nil || g.Stopped {
		t.Fatal("failed reset stopped task", g, err)
	}
}

func runningResetTask(t *testing.T, s *Store) graph.TaskRef {
	ctx := context.Background()
	created, assigned, err := s.RegisterGoal(ctx, graph.Goal{}, []graph.Task{{Status: graph.ReadyStatus}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetGoalStopped(ctx, created.ID, false); err != nil {
		t.Fatal(err)
	}
	ref := graph.TaskRef{GoalID: created.ID, ID: assigned[0].ID}
	task, err := s.Task(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := graph.Next(task, graph.Event{Kind: graph.AttemptStarted})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyTransition(ctx, ref, tr, time.Date(2026, 10, 16, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	return ref
}

func checkExecutionReset(t *testing.T, s *Store, before []graph.Task, order int64) {
	ctx := context.Background()
	control, err := s.ExecutionControl(ctx)
	if err != nil || control.AutoStart || control.Generation != 3 {
		t.Fatal(control, err)
	}
	for _, id := range []string{"T-1", "T-2", "T-3"} {
		state := executionState(t, s, "G-1", id)
		if state.Selected || state.Generation != 3 || state.FirstRequestOrder != order {
			t.Fatal(id, state)
		}
	}
	after, err := s.Tasks(ctx, "G-1")
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("reset changed lifecycle data", before, after, err)
	}
	if _, err := s.SelectExecution(ctx, ExecutionRequest{Scope: "project", Action: "start", ExpectedGeneration: 2}); !errors.Is(err, ErrExecutionGeneration) {
		t.Fatal("stale command admitted", err)
	}
}
