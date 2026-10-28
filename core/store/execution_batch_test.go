package store

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func checkExecutionBatch(t *testing.T) {
	s, _ := newExecutionStore(t)
	ctx := context.Background()
	for _, goal := range []string{"prior", "a", "b", "outside"} {
		addExecutionGoal(t, s, goal, "a")
	}
	for _, query := range []string{
		`INSERT INTO task_edges VALUES('a','prior','a','a'),('b','prior','a','a')`,
		`UPDATE tasks SET status='blocked',blocked_reason='gate_failed',attempt=3 WHERE goal_id='prior'`,
		`UPDATE tasks SET status='paused',pause_reason='user_stop',attempt=2 WHERE goal_id='a'`,
		`UPDATE tasks SET status='paused',pause_reason='answer_wait',attempt=2,execution_selected=1 WHERE goal_id='b'`,
		`UPDATE run_control SET auto_start=1`,
	} {
		if _, err := s.db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	executionCommand(t, s, 0, "task", "start", "outside/a")
	request := ExecutionRequest{Scope: "tasks", Action: "start", Targets: []string{"b/a", "a/a"}, ExpectedGeneration: 1}
	checkExecutionBatchCommand(t, s, request)
	checkExecutionBatchPauses(t, s, graph.AnswerWait)
	for _, goal := range []string{"prior", "a", "b"} {
		checkExecutionSelected(t, s, goal, "a", true, 2)
	}
	checkExecutionSelected(t, s, "outside", "a", true, 1)
	checkExecutionOrders(t, s, []string{"outside", "prior", "a", "b"})
	blocked, err := s.Task(ctx, graph.TaskRef{GoalID: "prior", ID: "a"})
	if err != nil || blocked.Status != graph.Blocked || blocked.Attempt != 3 || blocked.BlockedReason != "gate_failed" {
		t.Fatalf("batch start retried prerequisite: %+v %v", blocked, err)
	}
	request.Action, request.ExpectedGeneration = "stop", 2
	checkExecutionBatchCommand(t, s, request)
	checkExecutionBatchPauses(t, s, graph.UserStop)
	for _, goal := range []string{"a", "b"} {
		checkExecutionSelected(t, s, goal, "a", false, 3)
	}
	checkExecutionSelected(t, s, "prior", "a", true, 2)
	checkExecutionSelected(t, s, "outside", "a", true, 1)
	request.Action, request.ExpectedGeneration = "start", 3
	checkExecutionBatchCommand(t, s, request)
	checkExecutionBatchPauses(t, s, graph.UserStop)
	checkExecutionOrders(t, s, []string{"outside", "prior", "a", "b"})
	control, err := s.ExecutionControl(ctx)
	if err != nil || !control.AutoStart || control.Generation != 4 {
		t.Fatalf("batch changed auto: %+v %v", control, err)
	}
}

func checkExecutionBatchPauses(t *testing.T, s *Store, reason string) {
	for goal, want := range map[string]string{"a": graph.UserStop, "b": reason} {
		task, err := s.Task(context.Background(), graph.TaskRef{GoalID: goal, ID: "a"})
		if err != nil || task.Status != graph.Paused || task.PauseReason != want || task.Attempt != 2 {
			t.Fatalf("batch pause: %+v %v, want %s", task, err, want)
		}
	}
}

func checkExecutionBatchCommand(t *testing.T, s *Store, request ExecutionRequest) {
	before := executionCommandSnapshot(t, s)
	if err := s.CheckExecution(context.Background(), request); err != nil || before != executionCommandSnapshot(t, s) {
		t.Fatalf("batch preflight changed state or rejected request: %v", err)
	}
	if generation, err := s.SelectExecution(context.Background(), request); err != nil || generation != request.ExpectedGeneration+1 {
		t.Fatalf("batch command %+v: %d %v", request, generation, err)
	}
}

func checkExecutionBatchErrors(t *testing.T) {
	s, _ := newExecutionStore(t)
	ctx := context.Background()
	for _, goal := range []string{"g", "done", "closed", "comparison", "theora-other"} {
		addExecutionGoal(t, s, goal, "a")
	}
	for _, query := range []string{
		`UPDATE tasks SET status='done' WHERE goal_id='done'`,
		`UPDATE tasks SET status='blocked',blocked_reason='closed: withdrawn' WHERE goal_id='closed'`,
		`UPDATE tasks SET compare='{}' WHERE goal_id='comparison'`,
	} {
		if _, err := s.db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	for _, row := range []struct {
		name    string
		request ExecutionRequest
	}{
		{"Empty", ExecutionRequest{Scope: "tasks", Action: "start"}},
		{"Duplicate", ExecutionRequest{Scope: "tasks", Action: "start", Targets: []string{"g/a", "g/a"}}},
		{"InvalidID", ExecutionRequest{Scope: "tasks", Action: "stop", Targets: []string{"g/a", "g/a/extra"}}},
		{"Missing", ExecutionRequest{Scope: "tasks", Action: "start", Targets: []string{"g/a", "g/missing"}}},
		{"Done", ExecutionRequest{Scope: "tasks", Action: "start", Targets: []string{"g/a", "done/a"}}},
		{"Closed", ExecutionRequest{Scope: "tasks", Action: "stop", Targets: []string{"g/a", "closed/a"}}},
		{"Comparison", ExecutionRequest{Scope: "tasks", Action: "start", Targets: []string{"g/a", "comparison/a"}}},
		{"Reserved", ExecutionRequest{Scope: "tasks", Action: "stop", Targets: []string{"g/a", "theora-other/a"}}},
		{"Restart", ExecutionRequest{Scope: "tasks", Action: "restart", Targets: []string{"g/a"}}},
		{"Auto", ExecutionRequest{Scope: "tasks", Action: "auto", Targets: []string{"g/a"}}},
		{"MixedTarget", ExecutionRequest{Scope: "tasks", Action: "start", Target: "g/a", Targets: []string{"g/a"}}},
		{"ScalarList", ExecutionRequest{Scope: "task", Action: "start", Target: "g/a", Targets: []string{}}},
	} {
		t.Run(row.name, func(t *testing.T) {
			before := executionCommandSnapshot(t, s)
			if err := s.CheckExecution(ctx, row.request); err == nil {
				t.Fatal("preflight accepted invalid batch")
			}
			if _, err := s.SelectExecution(ctx, row.request); err == nil {
				t.Fatal("accepted invalid batch")
			}
			if before != executionCommandSnapshot(t, s) {
				t.Fatal("invalid batch changed selection, lifecycle, order, generation or events")
			}
		})
	}
	request := ExecutionRequest{Scope: "tasks", Action: "stop", Targets: []string{"g/a"}}
	if err := s.CheckExecution(ctx, request); err != nil {
		t.Fatal(err)
	}
	executionCommand(t, s, 0, "task", "start", "g/a")
	before := executionCommandSnapshot(t, s)
	if err := s.CheckExecution(ctx, request); !errors.Is(err, ErrExecutionGeneration) {
		t.Fatalf("stale preflight: %v", err)
	}
	if generation, err := s.SelectExecution(ctx, request); generation != 1 || !errors.Is(err, ErrExecutionGeneration) {
		t.Fatalf("stale batch: %d %v", generation, err)
	}
	if before != executionCommandSnapshot(t, s) {
		t.Fatal("stale batch changed state")
	}
}

func checkExecutionBatchRollback(t *testing.T) {
	for _, action := range []string{"start", "stop"} {
		for _, point := range []string{"task", "generation"} {
			t.Run(action+"/"+point, func(t *testing.T) {
				s, _ := newExecutionStore(t)
				addExecutionGoal(t, s, "a", "a")
				addExecutionGoal(t, s, "b", "a")
				if _, err := s.db.Exec(`UPDATE tasks SET status='paused',pause_reason='answer_wait',execution_selected=1,attempt=2`); err != nil {
					t.Fatal(err)
				}
				trigger := `CREATE TRIGGER reject_batch BEFORE UPDATE OF execution_selected ON tasks WHEN NEW.goal_id='b' BEGIN SELECT RAISE(ABORT,'batch rejected'); END`
				if point == "generation" {
					trigger = `CREATE TRIGGER reject_batch BEFORE UPDATE OF command_generation ON run_control BEGIN SELECT RAISE(ABORT,'batch rejected'); END`
				}
				if _, err := s.db.Exec(trigger); err != nil {
					t.Fatal(err)
				}
				request := ExecutionRequest{Scope: "tasks", Action: action, Targets: []string{"a/a", "b/a"}}
				before := executionCommandSnapshot(t, s)
				if err := s.CheckExecution(context.Background(), request); err != nil {
					t.Fatal(err)
				}
				if _, err := s.SelectExecution(context.Background(), request); err == nil {
					t.Fatal("expected batch write failure")
				}
				if before != executionCommandSnapshot(t, s) {
					t.Fatal("failed batch left partial selection, order, pause reason or generation")
				}
			})
		}
	}
}

func checkExecutionBatchSize(t *testing.T) {
	s, _ := newExecutionStore(t)
	var ids, targets []string
	for i := range 54 {
		id := fmt.Sprintf("t%02d", i)
		ids, targets = append(ids, id), append(targets, "g/"+id)
	}
	addExecutionGoal(t, s, "g", ids...)
	addExecutionGoal(t, s, "outside", "a")
	executionCommand(t, s, 0, "project", "start", "")
	request := ExecutionRequest{Scope: "tasks", Action: "stop", Targets: targets, ExpectedGeneration: 1}
	if generation, err := s.SelectExecution(context.Background(), request); err != nil || generation != 2 {
		t.Fatalf("54 task stop: %d %v", generation, err)
	}
	for _, id := range ids {
		checkExecutionSelected(t, s, "g", id, false, 2)
	}
	checkExecutionSelected(t, s, "g", "goal-review", true, 1)
	checkExecutionSelected(t, s, "outside", "a", true, 1)
}

func checkExecutionBatchRace(t *testing.T) {
	s, path := newExecutionStore(t)
	addExecutionGoal(t, s, "a", "a", "b")
	addExecutionGoal(t, s, "b", "a", "b")
	other, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	deadline, _ := t.Deadline()
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	type result struct {
		goal       string
		generation int64
		err        error
	}
	begin := make(chan struct{})
	results := make(chan result, 2)
	for i, db := range []*Store{s, other} {
		goal := []string{"a", "b"}[i]
		go func() {
			<-begin
			generation, err := db.SelectExecution(ctx, ExecutionRequest{Scope: "tasks", Action: "start", Targets: []string{goal + "/a", goal + "/b"}})
			results <- result{goal, generation, err}
		}()
	}
	close(begin)
	finished := []result{<-results, <-results}
	var winner string
	for _, result := range finished {
		if result.generation != 1 {
			t.Fatalf("batch generation=%d: %v", result.generation, result.err)
		}
		if result.err == nil {
			if winner != "" {
				t.Fatal("both batches won")
			}
			winner = result.goal
		} else if !errors.Is(result.err, ErrExecutionGeneration) {
			t.Fatal(result.err)
		}
	}
	if winner == "" {
		t.Fatal("neither batch won")
	}
	for _, goal := range []string{"a", "b"} {
		var generation int64
		if goal == winner {
			generation = 1
		}
		for _, id := range []string{"a", "b"} {
			checkExecutionSelected(t, s, goal, id, goal == winner, generation)
		}
		state := executionState(t, s, goal, "a")
		if state.FirstRequestOrder != generation {
			t.Fatalf("loser changed order: %+v", state)
		}
		checkExecutionSelected(t, s, goal, "goal-review", false, 0)
	}
	control, err := s.ExecutionControl(ctx)
	if err != nil || control != (ExecutionControl{Supported: true, Generation: 1}) {
		t.Fatalf("race control: %+v %v", control, err)
	}
}
