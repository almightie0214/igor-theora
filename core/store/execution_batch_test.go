package store

import (
	"context"
	"errors"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func checkExecutionBatch(t *testing.T) {
	s, _ := newExecutionStore(t)
	ctx := context.Background()
	for range 4 {
		addExecutionGoal(t, s, 1)
	}
	// G-1/T-1=prior, G-2/T-2=a, G-3/T-3=b, G-4/T-4=outside
	for _, query := range []string{
		`INSERT INTO task_edges VALUES('G-2','G-1','T-1','T-2'),('G-3','G-1','T-1','T-3')`,
		`UPDATE tasks SET status='blocked',blocked_reason='gate_failed',attempt=3 WHERE goal_id='G-1'`,
		`UPDATE tasks SET status='paused',pause_reason='user_stop',attempt=2 WHERE goal_id='G-2'`,
		`UPDATE tasks SET status='paused',pause_reason='answer_wait',attempt=2,execution_selected=1 WHERE goal_id='G-3'`,
		`UPDATE run_control SET auto_start=1`,
	} {
		if _, err := s.db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	executionCommand(t, s, 0, "task", "start", "G-4/T-4")
	request := ExecutionRequest{Scope: "tasks", Action: "start", Targets: []string{"G-3/T-3", "G-2/T-2"}, ExpectedGeneration: 1}
	checkExecutionBatchCommand(t, s, request)
	checkExecutionBatchPauses(t, s, graph.AnswerWait)
	for _, ref := range [][2]string{{"G-1", "T-1"}, {"G-2", "T-2"}, {"G-3", "T-3"}} {
		checkExecutionSelected(t, s, ref[0], ref[1], true, 2)
	}
	checkExecutionSelected(t, s, "G-4", "T-4", true, 1)
	batchOrder := []graph.TaskRef{{GoalID: "G-4", ID: "T-4"}, {GoalID: "G-1", ID: "T-1"}, {GoalID: "G-2", ID: "T-2"}, {GoalID: "G-3", ID: "T-3"}}
	checkExecutionOrders(t, s, batchOrder)
	blocked, err := s.Task(ctx, graph.TaskRef{GoalID: "G-1", ID: "T-1"})
	if err != nil || blocked.Status != graph.Blocked || blocked.Attempt != 3 || blocked.BlockedReason != "gate_failed" {
		t.Fatalf("batch start retried prerequisite: %+v %v", blocked, err)
	}
	request.Action, request.ExpectedGeneration = "stop", 2
	checkExecutionBatchCommand(t, s, request)
	checkExecutionBatchPauses(t, s, graph.UserStop)
	for _, ref := range [][2]string{{"G-2", "T-2"}, {"G-3", "T-3"}} {
		checkExecutionSelected(t, s, ref[0], ref[1], false, 3)
	}
	checkExecutionSelected(t, s, "G-1", "T-1", true, 2)
	checkExecutionSelected(t, s, "G-4", "T-4", true, 1)
	request.Action, request.ExpectedGeneration = "start", 3
	checkExecutionBatchCommand(t, s, request)
	checkExecutionBatchPauses(t, s, graph.UserStop)
	checkExecutionOrders(t, s, batchOrder)
	control, err := s.ExecutionControl(ctx)
	if err != nil || !control.AutoStart || control.Generation != 4 {
		t.Fatalf("batch changed auto: %+v %v", control, err)
	}
}

func checkExecutionBatchPauses(t *testing.T, s *Store, reason string) {
	for _, row := range []struct{ goal, task, want string }{
		{"G-2", "T-2", graph.UserStop},
		{"G-3", "T-3", reason},
	} {
		task, err := s.Task(context.Background(), graph.TaskRef{GoalID: row.goal, ID: row.task})
		if err != nil || task.Status != graph.Paused || task.PauseReason != row.want || task.Attempt != 2 {
			t.Fatalf("batch pause: %+v %v, want %s", task, err, row.want)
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
	// G-1/T-1=open, G-2/T-2=done, G-3/T-3=closed, G-4/T-4=comparison, G-5/T-5=other
	for range 5 {
		addExecutionGoal(t, s, 1)
	}
	for _, query := range []string{
		`UPDATE tasks SET status='done' WHERE goal_id='G-2'`,
		`UPDATE tasks SET status='blocked',blocked_reason='closed: withdrawn' WHERE goal_id='G-3'`,
		`UPDATE tasks SET compare='{}' WHERE goal_id='G-4'`,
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
		{"Duplicate", ExecutionRequest{Scope: "tasks", Action: "start", Targets: []string{"G-1/T-1", "G-1/T-1"}}},
		{"InvalidID", ExecutionRequest{Scope: "tasks", Action: "stop", Targets: []string{"G-1/T-1", "G-1/T-1/extra"}}},
		{"Missing", ExecutionRequest{Scope: "tasks", Action: "start", Targets: []string{"G-1/T-1", "G-1/T-99"}}},
		{"Done", ExecutionRequest{Scope: "tasks", Action: "start", Targets: []string{"G-1/T-1", "G-2/T-2"}}},
		{"Closed", ExecutionRequest{Scope: "tasks", Action: "stop", Targets: []string{"G-1/T-1", "G-3/T-3"}}},
		{"Comparison", ExecutionRequest{Scope: "tasks", Action: "start", Targets: []string{"G-1/T-1", "G-4/T-4"}}},
		{"Reserved", ExecutionRequest{Scope: "tasks", Action: "stop", Targets: []string{"G-1/T-1", DesignGoal + "/" + DesignTask}}},
		{"Restart", ExecutionRequest{Scope: "tasks", Action: "restart", Targets: []string{"G-1/T-1"}}},
		{"Auto", ExecutionRequest{Scope: "tasks", Action: "auto", Targets: []string{"G-1/T-1"}}},
		{"MixedTarget", ExecutionRequest{Scope: "tasks", Action: "start", Target: "G-1/T-1", Targets: []string{"G-1/T-1"}}},
		{"ScalarList", ExecutionRequest{Scope: "task", Action: "start", Target: "G-1/T-1", Targets: []string{}}},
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
	request := ExecutionRequest{Scope: "tasks", Action: "stop", Targets: []string{"G-1/T-1"}}
	if err := s.CheckExecution(ctx, request); err != nil {
		t.Fatal(err)
	}
	executionCommand(t, s, 0, "task", "start", "G-1/T-1")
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
				addExecutionGoal(t, s, 1)
				addExecutionGoal(t, s, 1)
				if _, err := s.db.Exec(`UPDATE tasks SET status='paused',pause_reason='answer_wait',execution_selected=1,attempt=2`); err != nil {
					t.Fatal(err)
				}
				trigger := `CREATE TRIGGER reject_batch BEFORE UPDATE OF execution_selected ON tasks WHEN NEW.goal_id='G-2' BEGIN SELECT RAISE(ABORT,'batch rejected'); END`
				if point == "generation" {
					trigger = `CREATE TRIGGER reject_batch BEFORE UPDATE OF command_generation ON run_control BEGIN SELECT RAISE(ABORT,'batch rejected'); END`
				}
				if _, err := s.db.Exec(trigger); err != nil {
					t.Fatal(err)
				}
				request := ExecutionRequest{Scope: "tasks", Action: action, Targets: []string{"G-1/T-1", "G-2/T-2"}}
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
	g, ids := addExecutionGoal(t, s, 54)
	outside, outIDs := addExecutionGoal(t, s, 1)
	targets := make([]string, 54)
	for i := range 54 {
		targets[i] = g + "/" + ids[i]
	}
	executionCommand(t, s, 0, "project", "start", "")
	request := ExecutionRequest{Scope: "tasks", Action: "stop", Targets: targets, ExpectedGeneration: 1}
	if generation, err := s.SelectExecution(context.Background(), request); err != nil || generation != 2 {
		t.Fatalf("54 task stop: %d %v", generation, err)
	}
	for _, id := range ids[:54] {
		checkExecutionSelected(t, s, g, id, false, 2)
	}
	checkExecutionSelected(t, s, g, ids[54], true, 1)
	checkExecutionSelected(t, s, outside, outIDs[0], true, 1)
}

func checkExecutionBatchRace(t *testing.T) {
	s, path := newExecutionStore(t)
	a, aIDs := addExecutionGoal(t, s, 2)
	b, bIDs := addExecutionGoal(t, s, 2)
	other, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	ctx := contractContext(t)
	type result struct {
		goal       string
		generation int64
		err        error
	}
	begin := make(chan struct{})
	results := make(chan result, 2)
	pairs := []struct {
		goal string
		ids  []string
	}{{a, aIDs}, {b, bIDs}}
	for i, db := range []*Store{s, other} {
		pair := pairs[i]
		go func() {
			<-begin
			generation, err := db.SelectExecution(ctx, ExecutionRequest{Scope: "tasks", Action: "start", Targets: []string{pair.goal + "/" + pair.ids[0], pair.goal + "/" + pair.ids[1]}})
			results <- result{pair.goal, generation, err}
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
	for _, pair := range pairs {
		var generation int64
		if pair.goal == winner {
			generation = 1
		}
		for _, id := range pair.ids[:2] {
			checkExecutionSelected(t, s, pair.goal, id, pair.goal == winner, generation)
		}
		state := executionState(t, s, pair.goal, pair.ids[0])
		if state.FirstRequestOrder != generation {
			t.Fatalf("loser changed order: %+v", state)
		}
		checkExecutionSelected(t, s, pair.goal, pair.ids[2], false, 0)
	}
	control, err := s.ExecutionControl(ctx)
	if err != nil || control != (ExecutionControl{Generation: 1}) {
		t.Fatalf("race control: %+v %v", control, err)
	}
}
