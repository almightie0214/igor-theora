package store

import (
	"context"
	"errors"
	"github.com/almightie0214/igor-theora/core/graph"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestExecutionActivation(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"ExecutionActivation", checkExecutionActivation},
		{"ExecutionParentReset", checkExecutionParentReset},
		{"ExecutionParentResetRollback", checkExecutionParentResetRollback},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkExecutionActivation(t *testing.T) {
	s, path := newExecutionStore(t)
	ctx := context.Background()
	addExecutionGoal(t, s, "g", "a", "b")
	ref := runningResetComparison(t, s, "theora-compare-activation")
	id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "implement", StartedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(ctx, id, "note", `{"activation":"keep"}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`UPDATE run_control SET execution_contract=0,auto_start=1;
		CREATE TRIGGER fail_activation BEFORE UPDATE OF auto_start ON run_control BEGIN SELECT RAISE(ABORT,'activation failed'); END`); err != nil {
		t.Fatal(err)
	}
	before, err := s.Tasks(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(filepath.Dir(path), "activation.sqlite3")
	if _, err := s.ActivateExecution(ctx, backup); err == nil {
		t.Fatal("activation ignored storage failure")
	}
	control, err := s.ExecutionControl(ctx)
	after, readErr := s.Tasks(ctx, "")
	if err != nil || readErr != nil || control.Contract != 0 || !control.AutoStart || !reflect.DeepEqual(before, after) {
		t.Fatal("failed activation did not roll back", control, before, after, err, readErr)
	}
	checkExecutionBackup(t, backup, id)
	finishExecutionActivation(t, s, ref, backup)
}

func checkExecutionParentReset(t *testing.T) {
	s, _ := newExecutionStore(t)
	ctx := context.Background()
	addExecutionGoal(t, s, "g", "a", "b")
	generation := executionCommand(t, s, 0, "project", "start", "")
	if _, err := s.SetExecutionAutoStart(ctx, true, generation); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("UPDATE tasks SET status='paused',attempt=2 WHERE id='a'"); err != nil {
		t.Fatal(err)
	}
	before, err := s.Tasks(ctx, "g")
	if err != nil {
		t.Fatal(err)
	}
	order := executionState(t, s, "g", "a").FirstRequestOrder
	generation, err = s.ResetExecution(ctx)
	if err != nil || generation != 3 {
		t.Fatal(generation, err)
	}
	checkExecutionReset(t, s, before, order)
	t.Run("inactive", testExecutionResetInactive)
}

func checkExecutionParentResetRollback(t *testing.T) {
	s, _ := newExecutionStore(t)
	ctx := context.Background()
	const goal = "theora-compare-reset"
	ref := runningResetComparison(t, s, goal)
	before := executionState(t, s, goal, "a")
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
	state := executionState(t, s, goal, "a")
	g, err := s.Goal(ctx, goal)
	if err != nil || !g.Stopped || state.Selected {
		t.Fatal("manual cold start left comparison selected", g, state, err)
	}
	task, err := s.Task(ctx, ref)
	if err != nil || task.Status != graph.Paused || task.Attempt != 1 {
		t.Fatal("manual cold start left comparison running", task, err)
	}
}

func checkFailedExecutionReset(t *testing.T, s *Store, ref graph.TaskRef, before TaskExecution) {
	ctx := context.Background()
	if state := executionState(t, s, ref.GoalID, ref.ID); state != before {
		t.Fatal("failed reset changed selection", state, before)
	}
	task, err := s.Task(ctx, ref)
	if err != nil || task.Status != graph.Running || task.Attempt != 1 {
		t.Fatal("failed reset changed comparison lifecycle", task, err)
	}
	g, err := s.Goal(ctx, ref.GoalID)
	if err != nil || g.Stopped {
		t.Fatal("failed reset stopped comparison", g, err)
	}
}

func runningResetComparison(t *testing.T, s *Store, goal string) graph.TaskRef {
	ctx := context.Background()
	if err := s.AddGoal(ctx, graph.Goal{ID: goal}, []graph.Task{{GoalID: goal, ID: "a", Status: graph.ReadyStatus, Compare: `{"pair":1,"arm":"a"}`}}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetGoalStopped(ctx, goal, false); err != nil {
		t.Fatal(err)
	}
	ref := graph.TaskRef{GoalID: goal, ID: "a"}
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

func testExecutionResetInactive(t *testing.T) {
	s, _ := newExecutionStore(t)
	ctx := context.Background()
	addExecutionGoal(t, s, "g", "a")
	if _, err := s.db.Exec("UPDATE run_control SET execution_contract=0,auto_start=1,command_generation=3; UPDATE tasks SET execution_selected=1 WHERE goal_id='g'"); err != nil {
		t.Fatal(err)
	}
	if generation, err := s.ResetExecution(ctx); err != nil || generation != 4 {
		t.Fatal(generation, err)
	}
	control, err := s.ExecutionControl(ctx)
	if err != nil || control.Contract != 0 || control.AutoStart || control.Generation != 4 {
		t.Fatal(control, err)
	}
	checkExecutionSelected(t, s, "g", "a", false, 4)
}

func checkExecutionReset(t *testing.T, s *Store, before []graph.Task, order int64) {
	ctx := context.Background()
	control, err := s.ExecutionControl(ctx)
	if err != nil || control.Contract != 1 || control.AutoStart || control.Generation != 3 {
		t.Fatal(control, err)
	}
	for _, id := range []string{"a", "b", "goal-review"} {
		state := executionState(t, s, "g", id)
		if state.Selected || state.Generation != 3 || state.FirstRequestOrder != order {
			t.Fatal(id, state)
		}
	}
	after, err := s.Tasks(ctx, "g")
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("reset changed lifecycle data", before, after, err)
	}
	if _, err := s.SelectExecution(ctx, ExecutionRequest{Scope: "project", Action: "start", ExpectedGeneration: 2}); !errors.Is(err, ErrExecutionGeneration) {
		t.Fatal("stale command admitted", err)
	}
}

func finishExecutionActivation(t *testing.T, s *Store, ref graph.TaskRef, backup string) {
	ctx := context.Background()
	if _, err := s.db.Exec("DROP TRIGGER fail_activation"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ActivateExecution(ctx, backup); err == nil {
		t.Fatal("overwrote nonempty backup")
	}
	if _, err := s.ActivateExecution(ctx, backup+".next"); err != nil {
		t.Fatal(err)
	}
	checkActivatedTasks(t, s, ref)
}

func checkActivatedTasks(t *testing.T, s *Store, ref graph.TaskRef) {
	ctx := context.Background()
	control, err := s.ExecutionControl(ctx)
	task, taskErr := s.Task(ctx, ref)
	runs, runErr := s.Runs(ctx, ref, nil)
	if err != nil || taskErr != nil || runErr != nil || control.Contract != 1 || control.AutoStart || task.Status != graph.Paused || task.Attempt != 1 || len(runs) != 1 || runs[0].Status != "running" {
		t.Fatal("activation lost lifecycle data", control, task, runs, err, taskErr, runErr)
	}
	tasks, err := s.Tasks(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range tasks {
		if state := executionState(t, s, task.GoalID, task.ID); state.Selected {
			t.Fatal("activation selected existing work", task, state)
		}
	}
}

func checkExecutionBackup(t *testing.T, backup string, id int64) {
	ctx := context.Background()
	copy, err := OpenReadOnly(backup)
	if err != nil {
		t.Fatal(err)
	}
	defer copy.Close()
	copied, err := copy.ExecutionControl(ctx)
	events, eventErr := copy.Events(ctx, id)
	if err != nil || eventErr != nil || copied.Contract != 0 || len(events) != 1 || !strings.Contains(events[0].Payload, "keep") {
		t.Fatal("backup omitted committed WAL", copied, events, err, eventErr)
	}
}
