package store

import (
	"context"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/graph"
	"math"
	"reflect"
	"testing"
	"time"
)

func TestExecutionCommands(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"ExecutionSelection", checkExecutionSelection},
		{"ExecutionSelectionErrors", checkExecutionSelectionErrors},
		{"Batch", checkExecutionBatch},
		{"BatchErrors", checkExecutionBatchErrors},
		{"BatchRollback", checkExecutionBatchRollback},
		{"Batch54", checkExecutionBatchSize},
		{"BatchRace", checkExecutionBatchRace},
		{"ExecutionParentReset", checkExecutionParentReset},
		{"ExecutionParentResetRollback", checkExecutionParentResetRollback},
		{"CompareSelection", checkCompareSelection},
		{"TaskRestart", checkExecutionTaskRestart},
		{"TaskRestartErrors", checkExecutionTaskRestartErrors},
		{"ExecutionAutoStart", checkExecutionAutoStart},
		{"GoalPriority", checkGoalPriority},
		{"GoalPriorityErrors", checkGoalPriorityErrors},
		{"GoalPriorityEnd", checkGoalPriorityEnd},
		{"WakeReadsConstant", checkExecutionWakeReads},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkExecutionSelection(t *testing.T) {
	t.Run("closure and task-only stop", testExecutionClosure)
	t.Run("snapshot excludes later registration", testExecutionSnapshot)
	t.Run("concurrent registration", testExecutionRegistration)
	t.Run("project restart and role isolation", testExecutionRestart)
	t.Run("late provider result", testExecutionLateResult)
}

func checkExecutionSelectionErrors(t *testing.T) {
	s, _ := newExecutionStore(t)
	ctx := context.Background()
	addExecutionGoal(t, s, "g", "a")
	for _, request := range []ExecutionRequest{
		{Scope: "project", Action: "auto"}, {Scope: "project", Action: "start", ExpectedGeneration: -1},
		{Scope: "project", Action: "start", Target: "g"}, {Scope: "task", Action: "start", Target: "g/nope"},
	} {
		if _, err := s.SelectExecution(ctx, request); err == nil {
			t.Fatalf("accepted %+v", request)
		}
	}
	// Failure after assigning first order and task selection rolls everything back.
	if _, err := s.db.Exec(`CREATE TRIGGER reject_selection BEFORE UPDATE OF command_generation ON run_control BEGIN SELECT RAISE(ABORT,'selection rejected'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SelectExecution(ctx, ExecutionRequest{Scope: "project", Action: "start"}); err == nil {
		t.Fatal("expected trigger failure")
	}
	checkExecutionSelected(t, s, "g", "a", false, 0)
	if state := executionState(t, s, "g", "a"); state.FirstRequestOrder != 0 {
		t.Fatalf("failed transaction assigned order: %+v", state)
	}
	if _, err := s.db.Exec("DROP TRIGGER reject_selection"); err != nil {
		t.Fatal(err)
	}
}

func checkExecutionTaskRestart(t *testing.T) {
	for _, row := range []struct {
		name, scope, action, target string
		ready                       bool
		statuses                    [2]graph.Status
		attempts                    [2]int
		selected                    [2]bool
	}{
		{"ReadyOnly", "task", "restart", "g/a", true, [2]graph.Status{graph.ReadyStatus, graph.Blocked}, [2]int{2, 3}, [2]bool{true, false}},
		{"TaskStart", "task", "start", "g/a", false, [2]graph.Status{graph.Blocked, graph.Blocked}, [2]int{3, 3}, [2]bool{true, false}},
		{"GoalStart", "goal", "start", "g", false, [2]graph.Status{graph.Blocked, graph.Blocked}, [2]int{3, 3}, [2]bool{true, true}},
	} {
		t.Run(row.name, func(t *testing.T) {
			s := executionBlockedTasks(t)
			ctx := context.Background()
			if row.ready {
				if _, err := s.db.Exec("UPDATE tasks SET status='ready',attempt=2,blocked_reason=NULL WHERE goal_id='g' AND id='a'"); err != nil {
					t.Fatal(err)
				}
			}
			request := ExecutionRequest{Scope: row.scope, Action: row.action, Target: row.target}
			before := executionCommandSnapshot(t, s)
			if err := s.CheckExecution(ctx, request); err != nil || before != executionCommandSnapshot(t, s) {
				t.Fatalf("check changed state or rejected request: %v", err)
			}
			generation := executionCommand(t, s, 0, row.scope, row.action, row.target)
			for i, id := range []string{"a", "b"} {
				checkExecutionRestartState(t, s, id, row.statuses[i], row.attempts[i])
				wantGeneration := int64(0)
				if row.selected[i] {
					wantGeneration = generation
				}
				checkExecutionSelected(t, s, "g", id, row.selected[i], wantGeneration)
			}
			if state := executionState(t, s, "g", "a"); state.FirstRequestOrder != 1 {
				t.Fatalf("first request order: %+v", state)
			}
			reviewGeneration := int64(0)
			if row.scope == "goal" {
				reviewGeneration = generation
			}
			checkExecutionSelected(t, s, "g", "goal-review", row.scope == "goal", reviewGeneration)
			var notes int
			if err := s.db.QueryRow("SELECT COUNT(*) FROM events").Scan(&notes); err != nil || notes != 0 {
				t.Fatalf("notes=%d: %v", notes, err)
			}
		})
	}
}

func checkExecutionRestartState(t *testing.T, s *Store, id string, status graph.Status, attempt int) {
	task, err := s.Task(context.Background(), graph.TaskRef{GoalID: "g", ID: id})
	reason := ""
	if status == graph.Blocked {
		reason = string(graph.GateFailed)
	}
	if err != nil || task.Status != status || task.Attempt != attempt || task.BlockedReason != reason {
		t.Fatalf("%s: %+v %v; want status=%s attempt=%d reason=%q", id, task, err, status, attempt, reason)
	}
}

func checkExecutionTaskRestartErrors(t *testing.T) {
	for _, row := range []struct {
		name    string
		request ExecutionRequest
		setup   string
		wantErr error
	}{
		{"GoalScope", ExecutionRequest{Scope: "goal", Action: "restart", Target: "g"}, "", nil},
		{"ProjectScope", ExecutionRequest{Scope: "project", Action: "restart"}, "", nil},
		{"Stale", ExecutionRequest{Scope: "task", Action: "restart", Target: "g/a"}, "UPDATE run_control SET command_generation=1", ErrExecutionGeneration},
		{"GenerationWrite", ExecutionRequest{Scope: "task", Action: "restart", Target: "g/a"}, `CREATE TRIGGER reject_restart BEFORE UPDATE OF command_generation ON run_control BEGIN SELECT RAISE(ABORT,'generation rejected'); END`, nil},
		{"Closed", ExecutionRequest{Scope: "task", Action: "restart", Target: "g/b"}, "UPDATE tasks SET blocked_reason='closed: withdrawn' WHERE goal_id='g' AND id='b'", ErrExecutionTargetEnded},
	} {
		t.Run(row.name, func(t *testing.T) {
			s := executionBlockedTasks(t)
			if row.setup != "" {
				if _, err := s.db.Exec(row.setup); err != nil {
					t.Fatal(err)
				}
			}
			before := executionCommandSnapshot(t, s)
			_, err := s.SelectExecution(context.Background(), row.request)
			if err == nil || (row.wantErr != nil && !errors.Is(err, row.wantErr)) {
				t.Fatalf("request error=%v, want %v", err, row.wantErr)
			}
			if before != executionCommandSnapshot(t, s) {
				t.Fatal("rejected restart changed state, selection, order, generation, or notes")
			}
		})
	}
}

func executionBlockedTasks(t *testing.T) *Store {
	s, _ := newExecutionStore(t)
	addExecutionGoal(t, s, "g", "a", "b")
	ctx := context.Background()
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, id := range []string{"a", "b"} {
		for _, stage := range []string{"implement", "gate"} {
			run, err := s.StartRun(ctx, Run{GoalID: "g", TaskID: id, Attempt: 3, Round: 1, Stage: stage, StartedAt: at})
			if err != nil {
				t.Fatal(err)
			}
			// A historical blocked Task without a current consuming failure remains restartable.
			if err := s.FinishRun(ctx, run, "interrupted", graph.Interrupted, "", at); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := s.db.Exec("UPDATE tasks SET status='blocked',attempt=3,blocked_reason=? WHERE goal_id='g' AND id IN ('a','b')", graph.GateFailed); err != nil {
		t.Fatal(err)
	}
	return s
}

func executionCommandSnapshot(t *testing.T, s *Store) string {
	control, err := s.ExecutionControl(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%+v/%s", control, goalUpdateSnapshot(t, s))
}

func checkExecutionAutoStart(t *testing.T) {
	t.Run("switches and internal registration", testExecutionAutoSwitches)
	t.Run("stopped Goal and prerequisite", testExecutionAutoUpdate)
	t.Run("project stop concurrent registration", testExecutionAutoStop)
	t.Run("project stop concurrent update", testExecutionAutoUpdateRace)
	t.Run("errors roll back", testExecutionAutoErrors)
}

func (p executionProvider) finish(ctx context.Context, s *Store, run int64, at time.Time) error {
	if err := s.AppendEvent(ctx, run, "model_response", p.response, at); err != nil {
		return err
	}
	return s.FinishRun(ctx, run, "interrupted", graph.Interrupted, "", at)
}

type executionProvider struct{ response string }

func testExecutionAutoErrors(t *testing.T) {
	s, _ := newExecutionStore(t)
	ctx := context.Background()
	if _, err := s.SetExecutionAutoStart(ctx, true, -1); err == nil {
		t.Fatal("accepted negative generation")
	}
	autoStartCommand(t, s, true, 0)
	if got, err := s.SetExecutionAutoStart(ctx, false, 0); got != 1 || !errors.Is(err, ErrExecutionGeneration) {
		t.Fatal(got, err)
	}
	if _, err := s.db.Exec(`CREATE TRIGGER reject_order BEFORE UPDATE OF first_request_order ON goals BEGIN SELECT RAISE(ABORT,'order rejected'); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(ctx, graph.Goal{ID: "failed"}, []graph.Task{{GoalID: "failed", ID: "a", Status: graph.ReadyStatus}}, nil); err == nil {
		t.Fatal("registration ignored selection error")
	}
	if _, err := s.Goal(ctx, "failed"); !errors.Is(err, ErrGoalNotFound) {
		t.Fatal("partial registration", err)
	}

}

func checkExecutionSelected(t *testing.T, s *Store, goal, id string, selected bool, generation int64) {
	state := executionState(t, s, goal, id)
	if state.Selected != selected || state.Generation != generation {
		t.Fatalf("%s/%s: %+v, want selected=%t generation=%d", goal, id, state, selected, generation)
	}
}

func autoStartCommand(t *testing.T, s *Store, enabled bool, generation int64) int64 {
	got, err := s.SetExecutionAutoStart(context.Background(), enabled, generation)
	if err != nil || got != generation+1 {
		t.Fatalf("auto=%t at %d: %d %v", enabled, generation, got, err)
	}
	return got
}

func testExecutionAutoUpdateRace(t *testing.T) {
	s, path := newExecutionStore(t)
	other, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	ctx := context.Background()
	generation := int64(0)
	for i := range 12 {
		goal := fmt.Sprintf("update-%d", i)
		addExecutionGoal(t, s, goal, "a")
		generation = autoStartCommand(t, s, true, generation)
		data := []byte(fmt.Sprintf(`{"id":%q,"add":[{"id":"b","title":"b","spec":"b","touches":[%q]}]}`, goal, goal+"/b"))
		begin := make(chan struct{})
		updated := make(chan error, 1)
		go func() {
			<-begin
			_, err := other.UpdateGoal(ctx, data, "designer")
			updated <- err
		}()
		close(begin)
		generation = executionCommand(t, s, generation, "project", "stop", "")
		if err := <-updated; err != nil {
			t.Fatal(err)
		}
		state := executionState(t, s, goal, "b")
		if state.Selected || (state.Generation != 0 && state.Generation != generation) || (state.FirstRequestOrder != 0) != (state.Generation != 0) {
			t.Fatalf("nonserial stop/update: %+v", state)
		}
		checkExecutionSelected(t, s, goal, "goal-review", false, state.Generation)
		checkExecutionSelected(t, s, goal, "a", false, generation)
	}

}

func testExecutionAutoStop(t *testing.T) {
	s, path := newExecutionStore(t)
	other, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	ctx := context.Background()
	generation := int64(0)
	for i := range 12 {
		generation = autoStartCommand(t, s, true, generation)
		goal := fmt.Sprintf("race-%d", i)
		begin := make(chan struct{})
		registered := make(chan error, 1)
		go func() {
			<-begin
			registered <- other.AddGoal(ctx, graph.Goal{ID: goal}, []graph.Task{{GoalID: goal, ID: "a", Status: graph.ReadyStatus}}, nil)
		}()
		close(begin)
		generation = executionCommand(t, s, generation, "project", "stop", "")
		if err := <-registered; err != nil {
			t.Fatal(err)
		}
		state := executionState(t, s, goal, "a")
		if state.Selected || (state.Generation != 0 && state.Generation != generation) {
			t.Fatalf("nonserial stop/registration: %+v", state)
		}
		control, err := other.ExecutionControl(ctx)
		if err != nil || control.AutoStart || control.Generation != generation {
			t.Fatalf("auto stop: %+v %v", control, err)
		}
		addExecutionGoal(t, other, fmt.Sprintf("later-%d", i), "a")
		checkExecutionSelected(t, s, fmt.Sprintf("later-%d", i), "a", false, 0)
	}
	generation = executionCommand(t, s, generation, "project", "start", "")
	addExecutionGoal(t, other, "after-start", "a")
	checkExecutionSelected(t, s, "after-start", "a", false, 0)
	checkExecutionSelected(t, s, "race-0", "a", true, generation)

}

func testExecutionAutoUpdate(t *testing.T) {
	s, _ := newExecutionStore(t)
	ctx := context.Background()
	addExecutionGoal(t, s, "g", "a")
	addExecutionGoal(t, s, "other", "a")
	generation := executionCommand(t, s, 0, "goal", "start", "other")
	generation = executionCommand(t, s, generation, "goal", "start", "g")
	generation = executionCommand(t, s, generation, "goal", "stop", "g")
	// An old Goal stop marker must not become a future-registration veto.
	if _, err := s.SetGoalStopped(ctx, "g", true); err != nil {
		t.Fatal(err)
	}
	generation = autoStartCommand(t, s, true, generation)
	data := []byte(`{"id":"g","add":[{"id":"b","title":"b","spec":"b","touches":["g/b"],"deps":["a"]}]}`)
	if _, err := s.UpdateGoal(ctx, data, "designer"); err != nil {
		t.Fatal(err)
	}
	checkExecutionSelected(t, s, "g", "a", false, 3)
	checkExecutionSelected(t, s, "g", "b", true, generation)
	checkExecutionSelected(t, s, "g", "goal-review", true, generation)
	checkExecutionSelected(t, s, "other", "a", true, 1)
	checkExecutionOrders(t, s, []string{"other", "g"})
	tasks, err := s.Tasks(ctx, "g")
	if err != nil {
		t.Fatal(err)
	}
	edges, err := s.Edges(ctx, "g")
	if err != nil {
		t.Fatal(err)
	}
	candidates := graph.ExecutionCandidates(tasks, edges, []graph.TaskRef{{GoalID: "g", ID: "b"}, {GoalID: "g", ID: "goal-review"}})
	if len(candidates) != 0 {
		t.Fatalf("auto start woke a stopped prerequisite: %+v", candidates)
	}
	generation = executionCommand(t, s, generation, "task", "stop", "g/goal-review")
	data = []byte(`{"id":"g","add":[{"id":"c","title":"c","spec":"c","touches":["g/c"]}]}`)
	if _, err := s.UpdateGoal(ctx, data, "human"); err != nil {
		t.Fatal(err)
	}
	checkExecutionSelected(t, s, "g", "c", true, generation)
	checkExecutionSelected(t, s, "g", "goal-review", false, generation)
	checkExecutionSelected(t, s, "g", "b", true, generation-1)

}

func checkExecutionOrders(t *testing.T, s *Store, goals []string) {
	for i, goal := range goals {
		if state := executionState(t, s, goal, "a"); state.FirstRequestOrder != int64(i+1) {
			t.Fatalf("%s: first order=%d, want %d", goal, state.FirstRequestOrder, i+1)
		}
	}
}

func testExecutionAutoSwitches(t *testing.T) {
	s, _ := newExecutionStore(t)
	addExecutionGoal(t, s, "before", "a")
	generation := autoStartCommand(t, s, true, 0)
	checkExecutionSelected(t, s, "before", "a", false, 0)
	addExecutionGoal(t, s, "after", "a", "b")
	for _, id := range []string{"a", "b", "goal-review"} {
		checkExecutionSelected(t, s, "after", id, true, generation)
	}
	checkExecutionOrders(t, s, []string{"after"})
	addExecutionGoal(t, s, "theora-synthetic", "a")
	checkExecutionSelected(t, s, "theora-synthetic", "a", false, 0)
	if err := s.AddGoal(context.Background(), graph.Goal{ID: "comparison"}, []graph.Task{{GoalID: "comparison", ID: "arm", Status: graph.ReadyStatus, Compare: `{"pair":1}`}}, nil); err != nil {
		t.Fatal(err)
	}
	checkExecutionSelected(t, s, "comparison", "arm", false, 0)
	generation = autoStartCommand(t, s, false, generation)
	checkExecutionSelected(t, s, "after", "a", true, 1)
	addExecutionGoal(t, s, "off", "a")
	checkExecutionSelected(t, s, "off", "a", false, 0)
	generation = autoStartCommand(t, s, true, generation)
	checkExecutionSelected(t, s, "off", "a", false, 0)
	addExecutionGoal(t, s, "again", "a")
	checkExecutionSelected(t, s, "again", "a", true, generation)
	checkExecutionOrders(t, s, []string{"after", "again"})

}

func testExecutionLateResult(t *testing.T) {
	s, _ := newExecutionStore(t)
	ctx := context.Background()
	addExecutionGoal(t, s, "g", "a")
	generation := executionCommand(t, s, 0, "task", "start", "g/a")
	if _, err := s.db.Exec("UPDATE tasks SET status='running',attempt=2 WHERE goal_id='g'"); err != nil {
		t.Fatal(err)
	}
	ref := graph.TaskRef{GoalID: "g", ID: "a"}
	at := time.Date(2026, 10, 15, 1, 0, 0, 0, time.UTC)
	run, err := s.StartRun(ctx, Run{GoalID: "g", TaskID: "a", Attempt: 2, Round: 1, Stage: "implement", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	generation = executionCommand(t, s, generation, "task", "stop", "g/a")
	checkExecutionSelected(t, s, "g", "a", false, generation)
	generation = executionCommand(t, s, generation, "task", "start", "g/a")
	checkExecutionSelected(t, s, "g", "a", true, generation)
	task, err := s.Task(ctx, ref)
	if err != nil || task.Status != graph.Running || task.Attempt != 2 {
		t.Fatalf("start while stopping dispatched: %+v %v", task, err)
	}
	provider := executionProvider{`{"Provider":"fake","Model":"scripted"}`}
	if err := provider.finish(ctx, s, run, at); err != nil {
		t.Fatal(err)
	}
	recordExecutionStop(t, s, task, at)
	state := executionState(t, s, "g", "a")
	if !state.Selected || state.Generation != generation {
		t.Fatalf("late result overwrote newer request: %+v", state)
	}
	task, err = s.Task(ctx, ref)
	if err != nil || task.Status != graph.Paused || task.Attempt != 2 {
		t.Fatalf("late cleanup: %+v %v", task, err)
	}
	runs, err := s.Runs(ctx, ref, nil)
	if err != nil || len(runs) != 1 || runs[0].Status != "interrupted" {
		t.Fatalf("selection created attempts or runs: %+v %v", runs, err)
	}
}

func recordExecutionStop(t *testing.T, s *Store, task graph.Task, at time.Time) {
	tr, err := graph.Next(task, graph.Event{Kind: graph.UserStopped})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyTransition(context.Background(), graph.TaskRef{GoalID: task.GoalID, ID: task.ID}, tr, at); err != nil {
		t.Fatal(err)
	}
}

func testExecutionRestart(t *testing.T) {
	s, _ := newExecutionStore(t)
	ctx := context.Background()
	noticePastBrief(t, s)
	addExecutionGoal(t, s, "g", "a", "b", "c")
	addExecutionGoal(t, s, "compare", "arm")
	for _, query := range []string{
		`UPDATE tasks SET compare='{"pair":1}',execution_selected=1,command_generation=19 WHERE goal_id='compare'`,
		`UPDATE tasks SET status='ready',blocked_reason=NULL,execution_selected=1,command_generation=20 WHERE goal_id IN ` + reservedGoals,
		`UPDATE tasks SET status='blocked',blocked_reason='needs_input: explain' WHERE goal_id='g' AND id='b'`,
		`UPDATE tasks SET status='done',merged_commit='published' WHERE goal_id='g' AND id='a'`,
		`UPDATE tasks SET status='blocked',blocked_reason='closed: withdrawn' WHERE goal_id='g' AND id='goal-review'`,
		`UPDATE tasks SET status='paused',attempt=2 WHERE goal_id='g' AND id='c'`,
		`UPDATE run_control SET auto_start=1`,
	} {
		if _, err := s.db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	before, err := s.Tasks(ctx, "g")
	if err != nil {
		t.Fatal(err)
	}
	generation := executionCommand(t, s, 0, "project", "start", "")
	checkExecutionSelected(t, s, "g", "a", false, 0)
	checkExecutionSelected(t, s, "g", "goal-review", false, 0)
	checkExecutionSelected(t, s, "g", "b", true, generation)
	checkExecutionSelected(t, s, "g", "c", true, generation)
	generation = executionCommand(t, s, generation, "task", "stop", "g/c")
	checkExecutionSelected(t, s, "g", "c", false, generation)
	generation = executionCommand(t, s, generation, "project", "start", "")
	checkExecutionSelected(t, s, "g", "c", true, generation)
	generation = executionCommand(t, s, generation, "project", "stop", "")
	for _, id := range []string{"b", "c"} {
		checkExecutionSelected(t, s, "g", id, false, generation)
	}
	control, err := s.ExecutionControl(ctx)
	if err != nil || control.AutoStart || control.Generation != generation {
		t.Fatalf("project stop: %+v %v", control, err)
	}
	after, err := s.Tasks(ctx, "g")
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("selection overwrote lifecycle: %+v %v", after, err)
	}
	checkExecutionSelected(t, s, "compare", "arm", true, 19)
	for _, ref := range []graph.TaskRef{{GoalID: DesignGoal, ID: DesignTask}, {GoalID: RetroGoal, ID: RetroTask}} {
		checkExecutionSelected(t, s, ref.GoalID, ref.ID, true, 20)
	}
	for _, target := range []string{"compare/arm", DesignGoal + "/" + DesignTask} {
		if _, err := s.SelectExecution(ctx, ExecutionRequest{Scope: "task", Action: "stop", Target: target, ExpectedGeneration: generation}); !errors.Is(err, graph.ErrExecutionTargetUnknown) {
			t.Fatalf("explicit excluded target %s: %v", target, err)
		}
	}
}

func testExecutionRegistration(t *testing.T) {
	s, path := newExecutionStore(t)
	other, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	addExecutionGoal(t, s, "existing", "a")
	for i := range 8 {
		goal := fmt.Sprintf("new-%d", i)
		begin := make(chan struct{})
		registered := make(chan error, 1)
		go func() {
			<-begin
			registered <- other.AddGoal(context.Background(), graph.Goal{ID: goal}, []graph.Task{{GoalID: goal, ID: "a", Status: graph.ReadyStatus}}, nil)
		}()
		close(begin)
		generation := executionCommand(t, s, int64(i), "project", "start", "")
		if err := <-registered; err != nil {
			t.Fatal(err)
		}
		state := executionState(t, s, goal, "a")
		if state.Selected {
			if state.Generation != generation || state.FirstRequestOrder == 0 {
				t.Fatalf("partial snapshot: %+v", state)
			}
		} else if state.Generation != 0 || state.FirstRequestOrder != 0 {
			t.Fatalf("registration changed execution: %+v", state)
		}
		checkExecutionSelected(t, s, "existing", "a", true, generation)
	}
}

func testExecutionSnapshot(t *testing.T) {
	s, _ := newExecutionStore(t)
	ctx := context.Background()
	addExecutionGoal(t, s, "g", "a", "b")
	generation := executionCommand(t, s, 0, "project", "start", "")
	// UpdateGoal extends goal-review's prerequisites after the start snapshot.
	data := []byte(`{"id":"g","add":[{"id":"new","title":"new","spec":"new","touches":["g/new"]}],"update":[{"id":"b","add_deps":["a"]}]}`)
	if _, err := s.UpdateGoal(ctx, data, "human"); err != nil {
		t.Fatal(err)
	}
	addExecutionGoal(t, s, "later", "a")
	checkExecutionSelected(t, s, "g", "goal-review", true, generation)
	checkExecutionSelected(t, s, "g", "new", false, 0)
	checkExecutionSelected(t, s, "later", "a", false, 0)
	if state := executionState(t, s, "later", "a"); state.FirstRequestOrder != 0 {
		t.Fatalf("registration assigned request order: %+v", state)
	}
	// Retransmission must not recompute a larger snapshot with new work.
	got, err := s.SelectExecution(ctx, ExecutionRequest{Scope: "project", Action: "start"})
	if !errors.Is(err, ErrExecutionGeneration) || got != generation {
		t.Fatalf("stale snapshot request: %d %v", got, err)
	}
	checkExecutionSelected(t, s, "g", "new", false, 0)
	generation = executionCommand(t, s, generation, "project", "start", "")
	checkExecutionSelected(t, s, "g", "new", true, generation)
	checkExecutionSelected(t, s, "later", "a", true, generation)
}

func testExecutionClosure(t *testing.T) {
	s, _ := newExecutionStore(t)
	ctx := context.Background()
	addExecutionGoal(t, s, "g", "a", "b", "c")
	addExecutionGoal(t, s, "other", "independent")
	generation := executionCommand(t, s, 0, "task", "start", "g/c")
	for _, id := range []string{"a", "b", "c"} {
		checkExecutionSelected(t, s, "g", id, true, generation)
	}
	checkExecutionSelected(t, s, "g", "goal-review", false, 0)
	checkExecutionSelected(t, s, "other", "independent", false, 0)
	generation = executionCommand(t, s, generation, "task", "stop", "g/c")
	checkExecutionSelected(t, s, "g", "a", true, 1)
	checkExecutionSelected(t, s, "g", "b", true, 1)
	checkExecutionSelected(t, s, "g", "c", false, generation)
	// A shared prerequisite is not reselected merely because a selected dependent waits for it; its status stays ready.
	generation = executionCommand(t, s, generation, "task", "start", "g/c")
	generation = executionCommand(t, s, generation, "task", "stop", "g/a")
	checkExecutionSelected(t, s, "g", "c", true, generation-1)
	tasks, err := s.Tasks(ctx, "g")
	if err != nil {
		t.Fatal(err)
	}
	refs := graph.ExecutionCandidates(tasks, []graph.Edge{{GoalID: "g", From: "a", To: "b"}, {GoalID: "g", From: "b", To: "c"}}, []graph.TaskRef{{GoalID: "g", ID: "b"}, {GoalID: "g", ID: "c"}})
	if len(refs) != 0 {
		t.Fatalf("dependent started without prerequisite: %+v", refs)
	}
	for _, task := range tasks {
		if task.Attempt != 0 || task.Status == graph.Running || task.Status == graph.Paused {
			t.Fatalf("selection changed lifecycle: %+v", task)
		}
	}
	// Cross-Goal edges include only their unfinished closure, not a Goal group.
	if _, err := s.db.Exec("INSERT INTO task_edges VALUES('g','other','independent','a')"); err != nil {
		t.Fatal(err)
	}
	generation = executionCommand(t, s, generation, "goal", "start", "g")
	checkExecutionSelected(t, s, "other", "independent", true, generation)
	generation = executionCommand(t, s, generation, "goal", "stop", "g")
	checkExecutionSelected(t, s, "other", "independent", true, generation-1)
}

func checkExecutionWakeReads(t *testing.T) {
	for _, row := range []struct {
		name       string
		goals, ids int
	}{
		{"OneGoalTenTasks", 1, 10},
		{"TenGoalsHundredTasks", 10, 10},
	} {
		t.Run(row.name, func(t *testing.T) {
			s, path := newExecutionStore(t)
			ctx := context.Background()
			for g := range row.goals {
				ids := make([]string, row.ids)
				for i := range ids {
					ids[i] = fmt.Sprintf("t%02d", i)
				}
				addExecutionGoal(t, s, fmt.Sprintf("g%02d", g), ids...)
			}
			// A reserved Goal is in neither read, while a cross-Goal dependency on it stays with its owning Goal.
			if _, err := s.db.Exec("INSERT INTO task_edges VALUES('g00','theora-designer','designer','t00')"); err != nil {
				t.Fatal(err)
			}
			wantTasks, wantEdges := concatenatedGraph(t, s)
			statements := wrapWriterWait(t, s, path, nil, nil)
			*statements = 0
			tasks, edges, err := s.Graph(ctx)
			if err != nil || *statements != 2 {
				t.Fatalf("Graph reads %d statements for %d goals: %v", *statements, row.goals, err)
			}
			if !reflect.DeepEqual(tasks, wantTasks) || !reflect.DeepEqual(edges, wantEdges) {
				t.Fatalf("Graph does not match concatenated Goals/Tasks/Edges: %d/%d tasks, %d/%d edges",
					len(tasks), len(wantTasks), len(edges), len(wantEdges))
			}
			checkExecutionConsoleReads(t, s, statements, tasks, edges)
			*statements = 0
			selections, err := s.TaskSelections(ctx)
			if err != nil || *statements != 1 {
				t.Fatalf("TaskSelections reads %d statements for %d Tasks: %v", *statements, len(tasks), err)
			}
			for _, task := range tasks {
				state, ok := selections[[2]string{task.GoalID, task.ID}]
				one := executionState(t, s, task.GoalID, task.ID)
				one.GoalReviewRunID = 0
				if !ok || state != one {
					t.Fatalf("%s/%s selection: %+v, present=%t; want %+v", task.GoalID, task.ID, state, ok, one)
				}
			}
		})
	}
}

func checkExecutionConsoleReads(t *testing.T, s *Store, statements *int, tasks []graph.Task, edges []graph.Edge) {
	*statements = 0
	console, err := s.ConsoleTasks(t.Context())
	if err != nil || *statements != 1 || len(console) != len(tasks) {
		t.Fatalf("ConsoleTasks reads %d statements, %d tasks: %v", *statements, len(console), err)
	}
	for i, row := range console {
		if !reflect.DeepEqual(row.Task, tasks[i]) || row.UpdatedAt == "" {
			t.Fatalf("console task %+v differs from graph task %+v", row, tasks[i])
		}
	}
	*statements = 0
	consoleEdges, err := s.ConsoleEdges(t.Context())
	if err != nil || *statements != 1 || !reflect.DeepEqual(consoleEdges, edges) {
		t.Fatalf("ConsoleEdges reads %d statements, %d edges: %v", *statements, len(consoleEdges), err)
	}
}

// The per-Goal reads the wake replaced: concatenating them is the batch read's expected value.
func concatenatedGraph(t *testing.T, s *Store) ([]graph.Task, []graph.Edge) {
	ctx := context.Background()
	goals, err := s.Goals(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var tasks []graph.Task
	var edges []graph.Edge
	for _, goal := range goals {
		part, err := s.Tasks(ctx, goal.ID)
		if err != nil {
			t.Fatal(err)
		}
		links, err := s.Edges(ctx, goal.ID)
		if err != nil {
			t.Fatal(err)
		}
		tasks = append(tasks, part...)
		for _, edge := range links {
			if edge.GoalID == goal.ID {
				edges = append(edges, edge)
			}
		}
	}
	return tasks, edges
}

func checkGoalPriority(t *testing.T) {
	s, path := newExecutionStore(t)
	ctx := context.Background()
	addExecutionGoal(t, s, "a", "a")
	addExecutionGoal(t, s, "b", "a")
	other, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	checkGoalPositions(t, other, 0, map[string]int{"a": 0, "b": 0})
	if _, err := other.db.Exec("UPDATE goals SET priority=-1 WHERE id='a'"); err == nil {
		t.Fatal("priority permits negative values")
	}
	if err := other.Close(); err != nil {
		t.Fatal(err)
	}
	if got, err := s.SetGoalPriority(ctx, []string{"b", "a"}, 0); err != nil || got != 1 {
		t.Fatal(got, err)
	}
	checkGoalPositions(t, s, 1, map[string]int{"a": 2, "b": 1})
	checkExecutionSelected(t, s, "a", "a", false, 0)
	checkExecutionSelected(t, s, "b", "a", false, 0)
	other, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	checkGoalPositions(t, other, 1, map[string]int{"a": 2, "b": 1})
	if got, err := other.SetGoalPriority(ctx, []string{"a"}, 1); err != nil || got != 2 {
		t.Fatal(got, err)
	}
	checkGoalPositions(t, s, 2, map[string]int{"a": 1, "b": 0})
	if got, err := s.SetGoalPriority(ctx, nil, 2); err != nil || got != 3 {
		t.Fatal(got, err)
	}
	checkGoalPositions(t, other, 3, map[string]int{"a": 0, "b": 0})
}

func checkGoalPositions(t *testing.T, s *Store, generation int64, positions map[string]int) {
	ctx := context.Background()
	control, err := s.ExecutionControl(ctx)
	if err != nil || control.Generation != generation {
		t.Fatalf("control=%+v, err=%v; want generation %d", control, err, generation)
	}
	for id, want := range positions {
		goal, err := s.Goal(ctx, id)
		if err != nil || goal.Priority != want {
			t.Fatalf("goal %s=%+v, err=%v; want priority %d", id, goal, err, want)
		}
	}
}

func checkGoalPriorityErrors(t *testing.T) {
	s, _ := newExecutionStore(t)
	ctx := context.Background()
	for _, goal := range []string{"a", "b", "done", "closed", "comparison", "theora-other"} {
		addExecutionGoal(t, s, goal, "a")
	}
	for _, query := range []string{
		"UPDATE tasks SET status='done' WHERE goal_id='done'",
		"UPDATE tasks SET status='blocked',blocked_reason='closed: withdrawn' WHERE goal_id='closed'",
		"UPDATE tasks SET compare='{}' WHERE goal_id='comparison'",
	} {
		if _, err := s.db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.SetGoalPriority(ctx, []string{"a", "b"}, 0); err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		name     string
		goals    []string
		expected int64
	}{
		{"negative", []string{"b"}, -1},
		{"stale", []string{"b"}, 0},
		{"unknown", []string{"b", "absent"}, 1},
		{"reserved", []string{"b", "theora-other"}, 1},
		{"comparison", []string{"b", "comparison"}, 1},
		{"done", []string{"b", "done"}, 1},
		{"closed", []string{"b", "closed"}, 1},
		{"duplicate", []string{"b", "b"}, 1},
	} {
		t.Run(row.name, func(t *testing.T) {
			if _, err := s.SetGoalPriority(ctx, row.goals, row.expected); err == nil {
				t.Fatal("accepted invalid priority list")
			}
			checkGoalPositions(t, s, 1, map[string]int{"a": 1, "b": 2})
		})
	}
	if _, err := s.db.Exec(`CREATE TRIGGER reject_priority BEFORE UPDATE OF command_generation ON run_control BEGIN SELECT RAISE(ABORT,'priority rejected'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetGoalPriority(ctx, []string{"b"}, 1); err == nil {
		t.Fatal("expected priority generation write failure")
	}
	checkGoalPositions(t, s, 1, map[string]int{"a": 1, "b": 2})
	if _, err := s.db.Exec("DROP TRIGGER reject_priority"); err != nil {
		t.Fatal(err)
	}
	if got, err := s.SetGoalPriority(ctx, nil, 1); err != nil || got != 2 {
		t.Fatal(got, err)
	}
	checkGoalPositions(t, s, 2, map[string]int{"a": 0, "b": 0})
	if _, err := s.db.Exec("UPDATE run_control SET command_generation=?", int64(math.MaxInt64)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetGoalPriority(ctx, nil, math.MaxInt64); !errors.Is(err, ErrExecutionSequenceFull) {
		t.Fatal(err)
	}
	checkGoalPositions(t, s, math.MaxInt64, map[string]int{"a": 0, "b": 0})
}

func checkGoalPriorityEnd(t *testing.T) {
	for _, ending := range []string{"done", "closed", "unranked", "overflow"} {
		t.Run(ending, func(t *testing.T) { checkPriorityEnding(t, ending) })
	}
}

func checkPriorityEnding(t *testing.T, ending string) {
	s, _ := newExecutionStore(t)
	ctx := context.Background()
	addExecutionGoal(t, s, "g", "a", "b")
	generation := int64(0)
	if ending != "unranked" {
		var err error
		generation, err = s.SetGoalPriority(ctx, []string{"g"}, 0)
		if err != nil {
			t.Fatal(err)
		}
	}
	if ending == "overflow" {
		if _, err := s.db.Exec("UPDATE run_control SET command_generation=?", int64(math.MaxInt64)); err != nil {
			t.Fatal(err)
		}
		if _, err := s.CloseGoal(ctx, "g", "withdrawn", "human"); !errors.Is(err, ErrExecutionSequenceFull) {
			t.Fatal(err)
		}
		checkGoalPositions(t, s, math.MaxInt64, map[string]int{"g": 1})
		tasks, err := s.Tasks(ctx, "g")
		if err != nil {
			t.Fatal(err)
		}
		for _, task := range tasks {
			if task.Status == graph.Blocked {
				t.Fatal("overflow committed a partial Goal closure")
			}
		}
		return
	}
	if ending == "done" {
		checkPriorityDone(t, s, generation)
		return
	}
	if _, err := s.CloseGoal(ctx, "g", "withdrawn", "human"); err != nil {
		t.Fatal(err)
	}
	if ending != "unranked" {
		generation++
	}
	checkGoalPositions(t, s, generation, map[string]int{"g": 0})
	if err := s.Reopen(ctx, graph.TaskRef{GoalID: "g", ID: "a"}, "human"); err != nil {
		t.Fatal(err)
	}
	checkGoalPositions(t, s, generation+1, map[string]int{"g": 0})
}

func checkPriorityDone(t *testing.T, s *Store, generation int64) {
	ctx := context.Background()
	for _, id := range []string{"a", "b", "goal-review"} {
		ref := graph.TaskRef{GoalID: "g", ID: id}
		for _, kind := range []graph.EventKind{graph.DependenciesDone, graph.AttemptStarted, graph.AttemptMerged} {
			task, err := s.Task(ctx, ref)
			if err != nil {
				t.Fatal(err)
			}
			if kind == graph.DependenciesDone && task.Status == graph.ReadyStatus {
				continue
			}
			tr, err := graph.Next(task, graph.Event{Kind: kind, AllDependenciesDone: true, Commit: "landed"})
			if err != nil {
				t.Fatal(err)
			}
			if err := s.ApplyTransition(ctx, ref, tr, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
				t.Fatal(err)
			}
		}
		want := 1
		if id == "goal-review" {
			want = 0
			generation++
		}
		checkGoalPositions(t, s, generation, map[string]int{"g": want})
	}
}
