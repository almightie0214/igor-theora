package store

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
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
		{"ConsoleGoalReads", checkConsoleGoalReads},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkConsoleGoalReads(t *testing.T) {
	s, path := newExecutionStore(t)
	ctx := t.Context()
	for range 4 {
		addExecutionGoal(t, s, 2)
	}
	if _, err := s.db.Exec(`INSERT INTO task_edges VALUES('G-1','G-2','T-4','T-1'),('G-3','G-1','T-2','T-7')`); err != nil {
		t.Fatal(err)
	}
	statements := wrapWriterWait(t, s, path, nil, nil)
	for _, row := range []struct {
		goal  string
		refs  []string
		edges []graph.Edge
	}{
		{"G-1", []string{"G-1/T-1", "G-1/T-2", "G-1/T-3", "G-2/T-4"}, []graph.Edge{
			{GoalID: "G-1", FromGoal: "G-1", From: "T-1", To: "T-2"},
			{GoalID: "G-1", FromGoal: "G-1", From: "T-1", To: "T-3"},
			{GoalID: "G-1", FromGoal: "G-1", From: "T-2", To: "T-3"},
			{GoalID: "G-1", FromGoal: "G-2", From: "T-4", To: "T-1"},
			{GoalID: "G-3", FromGoal: "G-1", From: "T-2", To: "T-7"},
		}},
		{"G-999", nil, nil},
	} {
		t.Run(row.goal, func(t *testing.T) {
			*statements = 0
			tasks, err := s.ConsoleTasks(ctx, row.goal)
			if err != nil || *statements != 1 {
				t.Fatalf("ConsoleTasks statements=%d: %v", *statements, err)
			}
			var refs []string
			for _, task := range tasks {
				refs = append(refs, task.GoalID+"/"+task.ID)
			}
			if !reflect.DeepEqual(refs, row.refs) {
				t.Fatalf("ConsoleTasks refs=%v, want %v", refs, row.refs)
			}
			*statements = 0
			edges, err := s.ConsoleEdges(ctx, row.goal)
			if err != nil || *statements != 1 || !reflect.DeepEqual(edges, row.edges) {
				t.Fatalf("ConsoleEdges statements=%d: %+v %v; want %+v", *statements, edges, err, row.edges)
			}
		})
	}
	*statements = 0
	tasks, err := s.ConsoleTasks(ctx, "")
	if err != nil || *statements != 1 || len(tasks) != 12 {
		t.Fatalf("all ConsoleTasks statements=%d: %d tasks, %v", *statements, len(tasks), err)
	}
	*statements = 0
	edges, err := s.ConsoleEdges(ctx, "")
	if err != nil || *statements != 1 || len(edges) != 14 {
		t.Fatalf("all ConsoleEdges statements=%d: %d edges, %v", *statements, len(edges), err)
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
	g, ids := addExecutionGoal(t, s, 1)
	for _, request := range []ExecutionRequest{
		{Scope: "project", Action: "auto"}, {Scope: "project", Action: "start", ExpectedGeneration: -1},
		{Scope: "project", Action: "start", Target: g}, {Scope: "task", Action: "start", Target: g + "/T-999"},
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
	checkExecutionSelected(t, s, g, ids[0], false, 0)
	if state := executionState(t, s, g, ids[0]); state.FirstRequestOrder != 0 {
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
		{"ReadyOnly", "task", "restart", "G-1/T-1", true, [2]graph.Status{graph.ReadyStatus, graph.Blocked}, [2]int{2, 3}, [2]bool{true, false}},
		{"TaskStart", "task", "start", "G-1/T-1", false, [2]graph.Status{graph.Blocked, graph.Blocked}, [2]int{3, 3}, [2]bool{true, false}},
		{"GoalStart", "goal", "start", "G-1", false, [2]graph.Status{graph.Blocked, graph.Blocked}, [2]int{3, 3}, [2]bool{true, true}},
	} {
		t.Run(row.name, func(t *testing.T) {
			s := executionBlockedTasks(t)
			ctx := context.Background()
			if row.ready {
				if _, err := s.db.Exec("UPDATE tasks SET status='ready',attempt=2,blocked_reason=NULL WHERE goal_id='G-1' AND id='T-1'"); err != nil {
					t.Fatal(err)
				}
			}
			request := ExecutionRequest{Scope: row.scope, Action: row.action, Target: row.target}
			before := executionCommandSnapshot(t, s)
			if err := s.CheckExecution(ctx, request); err != nil || before != executionCommandSnapshot(t, s) {
				t.Fatalf("check changed state or rejected request: %v", err)
			}
			generation := executionCommand(t, s, 0, row.scope, row.action, row.target)
			for i, id := range []string{"T-1", "T-2"} {
				checkExecutionRestartState(t, s, id, row.statuses[i], row.attempts[i])
				wantGeneration := int64(0)
				if row.selected[i] {
					wantGeneration = generation
				}
				checkExecutionSelected(t, s, "G-1", id, row.selected[i], wantGeneration)
			}
			if state := executionState(t, s, "G-1", "T-1"); state.FirstRequestOrder != 1 {
				t.Fatalf("first request order: %+v", state)
			}
			reviewGeneration := int64(0)
			if row.scope == "goal" {
				reviewGeneration = generation
			}
			checkExecutionSelected(t, s, "G-1", "T-3", row.scope == "goal", reviewGeneration)
			var notes int
			if err := s.db.QueryRow("SELECT COUNT(*) FROM events").Scan(&notes); err != nil || notes != 0 {
				t.Fatalf("notes=%d: %v", notes, err)
			}
		})
	}
}

func checkExecutionRestartState(t *testing.T, s *Store, id string, status graph.Status, attempt int) {
	task, err := s.Task(context.Background(), graph.TaskRef{GoalID: "G-1", ID: id})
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
		{"GoalScope", ExecutionRequest{Scope: "goal", Action: "restart", Target: "G-1"}, "", nil},
		{"ProjectScope", ExecutionRequest{Scope: "project", Action: "restart"}, "", nil},
		{"Stale", ExecutionRequest{Scope: "task", Action: "restart", Target: "G-1/T-1"}, "UPDATE run_control SET command_generation=1", ErrExecutionGeneration},
		{"GenerationWrite", ExecutionRequest{Scope: "task", Action: "restart", Target: "G-1/T-1"}, `CREATE TRIGGER reject_restart BEFORE UPDATE OF command_generation ON run_control BEGIN SELECT RAISE(ABORT,'generation rejected'); END`, nil},
		{"Closed", ExecutionRequest{Scope: "task", Action: "restart", Target: "G-1/T-2"}, "UPDATE tasks SET blocked_reason='closed: withdrawn' WHERE goal_id='G-1' AND id='T-2'", ErrExecutionTargetEnded},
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
	addExecutionGoal(t, s, 2)
	ctx := context.Background()
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, id := range []string{"T-1", "T-2"} {
		for _, stage := range []string{"implement", "gate"} {
			run, err := s.StartRun(ctx, Run{GoalID: "G-1", TaskID: id, Attempt: 3, Round: 1, Stage: stage, StartedAt: at})
			if err != nil {
				t.Fatal(err)
			}
			// A historical blocked Task without a current consuming failure remains restartable.
			if err := s.FinishRun(ctx, run, "interrupted", graph.Interrupted, "", at); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := s.db.Exec("UPDATE tasks SET status='blocked',attempt=3,blocked_reason=? WHERE goal_id='G-1' AND id IN ('T-1','T-2')", graph.GateFailed); err != nil {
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
	if err := s.AddGoal(ctx, graph.Goal{Title: "failed", Spec: "s"}, []graph.Task{{Title: "a", Spec: "s", Status: graph.ReadyStatus}}, nil); err == nil {
		t.Fatal("registration ignored selection error")
	}
	if _, err := s.Goal(ctx, "G-1"); !errors.Is(err, ErrGoalNotFound) {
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
	for range 12 {
		goal, ids := addExecutionGoal(t, s, 1)
		generation = autoStartCommand(t, s, true, generation)
		data := []byte(fmt.Sprintf(`{"id":%q,"add":[{"title":"b","spec":"b","touches":[%q]}]}`, goal, goal+"/b"))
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
		tasks, err := s.Tasks(ctx, goal)
		if err != nil || len(tasks) != 3 {
			t.Fatalf("tasks after update: %+v %v", tasks, err)
		}
		state := executionState(t, s, goal, tasks[1].ID)
		if state.Selected || (state.Generation != 0 && state.Generation != generation) || (state.FirstRequestOrder != 0) != (state.Generation != 0) {
			t.Fatalf("nonserial stop/update: %+v", state)
		}
		checkExecutionSelected(t, s, goal, tasks[2].ID, false, state.Generation)
		checkExecutionSelected(t, s, goal, ids[0], false, generation)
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
	var firstGoal, firstTask string
	for i := range 12 {
		generation = autoStartCommand(t, s, true, generation)
		begin := make(chan struct{})
		type regResult struct {
			goal, task string
			err        error
		}
		registered := make(chan regResult, 1)
		go func() {
			<-begin
			g, ts, err := other.RegisterGoal(ctx, graph.Goal{Title: fmt.Sprintf("race-%d", i), Spec: "s"}, []graph.Task{{Title: "a", Spec: "s", Status: graph.ReadyStatus}}, nil)
			var tid string
			if len(ts) > 0 {
				tid = ts[0].ID
			}
			registered <- regResult{g.ID, tid, err}
		}()
		close(begin)
		generation = executionCommand(t, s, generation, "project", "stop", "")
		res := <-registered
		if res.err != nil {
			t.Fatal(res.err)
		}
		if i == 0 {
			firstGoal, firstTask = res.goal, res.task
		}
		state := executionState(t, s, res.goal, res.task)
		if state.Selected || (state.Generation != 0 && state.Generation != generation) {
			t.Fatalf("nonserial stop/registration: %+v", state)
		}
		control, err := other.ExecutionControl(ctx)
		if err != nil || control.AutoStart || control.Generation != generation {
			t.Fatalf("auto stop: %+v %v", control, err)
		}
		laterGoal, laterIDs := addExecutionGoal(t, other, 1)
		checkExecutionSelected(t, s, laterGoal, laterIDs[0], false, 0)
	}
	generation = executionCommand(t, s, generation, "project", "start", "")
	afterGoal, afterIDs := addExecutionGoal(t, other, 1)
	checkExecutionSelected(t, s, afterGoal, afterIDs[0], false, 0)
	checkExecutionSelected(t, s, firstGoal, firstTask, true, generation)
}

func testExecutionAutoUpdate(t *testing.T) {
	s, _ := newExecutionStore(t)
	ctx := context.Background()
	g, gIDs := addExecutionGoal(t, s, 1)
	other, otherIDs := addExecutionGoal(t, s, 1)
	generation := executionCommand(t, s, 0, "goal", "start", other)
	generation = executionCommand(t, s, generation, "goal", "start", g)
	generation = executionCommand(t, s, generation, "goal", "stop", g)
	// An old Goal stop marker must not become a future-registration veto.
	if _, err := s.SetGoalStopped(ctx, g, true); err != nil {
		t.Fatal(err)
	}
	generation = autoStartCommand(t, s, true, generation)
	data := []byte(fmt.Sprintf(`{"id":%q,"add":[{"title":"b","spec":"b","touches":["g/b"],"deps":[%q]}]}`, g, gIDs[0]))
	if _, err := s.UpdateGoal(ctx, data, "designer"); err != nil {
		t.Fatal(err)
	}
	checkExecutionSelected(t, s, g, gIDs[0], false, 3)
	checkExecutionSelected(t, s, g, "T-3", true, generation)
	checkExecutionSelected(t, s, g, "T-4", true, generation)
	checkExecutionSelected(t, s, other, otherIDs[0], true, 1)
	checkExecutionOrders(t, s, []graph.TaskRef{{GoalID: other, ID: otherIDs[0]}, {GoalID: g, ID: gIDs[0]}})
	tasks, err := s.Tasks(ctx, g)
	if err != nil {
		t.Fatal(err)
	}
	edges, err := s.Edges(ctx, g)
	if err != nil {
		t.Fatal(err)
	}
	candidates := graph.ExecutionCandidates(tasks, edges, []graph.TaskRef{{GoalID: g, ID: "T-3"}, {GoalID: g, ID: "T-4"}})
	if len(candidates) != 0 {
		t.Fatalf("auto start woke a stopped prerequisite: %+v", candidates)
	}
	generation = executionCommand(t, s, generation, "task", "stop", g+"/T-4")
	data = []byte(fmt.Sprintf(`{"id":%q,"add":[{"title":"c","spec":"c","touches":["g/c"]}]}`, g))
	if _, err := s.UpdateGoal(ctx, data, "human"); err != nil {
		t.Fatal(err)
	}
	checkExecutionSelected(t, s, g, "T-5", true, generation)
	checkExecutionSelected(t, s, g, "T-4", false, generation)
	checkExecutionSelected(t, s, g, "T-3", true, generation-1)
}

func checkExecutionOrders(t *testing.T, s *Store, refs []graph.TaskRef) {
	for i, ref := range refs {
		if state := executionState(t, s, ref.GoalID, ref.ID); state.FirstRequestOrder != int64(i+1) {
			t.Fatalf("%s: first order=%d, want %d", ref.GoalID, state.FirstRequestOrder, i+1)
		}
	}
}

func testExecutionAutoSwitches(t *testing.T) {
	s, _ := newExecutionStore(t)
	before, beforeIDs := addExecutionGoal(t, s, 1)
	generation := autoStartCommand(t, s, true, 0)
	checkExecutionSelected(t, s, before, beforeIDs[0], false, 0)
	after, afterIDs := addExecutionGoal(t, s, 2)
	for _, id := range afterIDs {
		checkExecutionSelected(t, s, after, id, true, generation)
	}
	checkExecutionOrders(t, s, []graph.TaskRef{{GoalID: after, ID: afterIDs[0]}})
	cmpGoal, cmpTasks, err := s.RegisterGoal(context.Background(), graph.Goal{Title: "compare-goal", Spec: "s", Compare: true}, []graph.Task{{Title: "a", Spec: "s", Status: graph.ReadyStatus}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	checkExecutionSelected(t, s, cmpGoal.ID, cmpTasks[0].ID, false, 0)
	cmp2Goal, cmp2Tasks, err := s.RegisterGoal(context.Background(), graph.Goal{Title: "comparison", Spec: "s"}, []graph.Task{{Title: "arm", Spec: "s", Status: graph.ReadyStatus, Compare: `{"pair":1}`}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	checkExecutionSelected(t, s, cmp2Goal.ID, cmp2Tasks[0].ID, false, 0)
	generation = autoStartCommand(t, s, false, generation)
	checkExecutionSelected(t, s, after, afterIDs[0], true, 1)
	off, offIDs := addExecutionGoal(t, s, 1)
	checkExecutionSelected(t, s, off, offIDs[0], false, 0)
	generation = autoStartCommand(t, s, true, generation)
	checkExecutionSelected(t, s, off, offIDs[0], false, 0)
	again, againIDs := addExecutionGoal(t, s, 1)
	checkExecutionSelected(t, s, again, againIDs[0], true, generation)
	checkExecutionOrders(t, s, []graph.TaskRef{{GoalID: after, ID: afterIDs[0]}, {GoalID: again, ID: againIDs[0]}})
}

func testExecutionLateResult(t *testing.T) {
	s, _ := newExecutionStore(t)
	ctx := context.Background()
	g, ids := addExecutionGoal(t, s, 1)
	target := g + "/" + ids[0]
	generation := executionCommand(t, s, 0, "task", "start", target)
	if _, err := s.db.Exec("UPDATE tasks SET status='running',attempt=2 WHERE goal_id=?", g); err != nil {
		t.Fatal(err)
	}
	ref := graph.TaskRef{GoalID: g, ID: ids[0]}
	at := time.Date(2026, 10, 15, 1, 0, 0, 0, time.UTC)
	run, err := s.StartRun(ctx, Run{GoalID: g, TaskID: ids[0], Attempt: 2, Round: 1, Stage: "implement", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	generation = executionCommand(t, s, generation, "task", "stop", target)
	checkExecutionSelected(t, s, g, ids[0], false, generation)
	generation = executionCommand(t, s, generation, "task", "start", target)
	checkExecutionSelected(t, s, g, ids[0], true, generation)
	task, err := s.Task(ctx, ref)
	if err != nil || task.Status != graph.Running || task.Attempt != 2 {
		t.Fatalf("start while stopping dispatched: %+v %v", task, err)
	}
	provider := executionProvider{`{"Provider":"fake","Model":"scripted"}`}
	if err := provider.finish(ctx, s, run, at); err != nil {
		t.Fatal(err)
	}
	recordExecutionStop(t, s, task, at)
	state := executionState(t, s, g, ids[0])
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
	g, gIDs := addExecutionGoal(t, s, 3)
	cmp, cmpIDs := addExecutionGoal(t, s, 1)
	for _, query := range []string{
		`UPDATE tasks SET compare='{"pair":1}',execution_selected=1,command_generation=19 WHERE goal_id='G-2'`,
		`UPDATE tasks SET status='ready',blocked_reason=NULL,execution_selected=1,command_generation=20 WHERE goal_id IN ` + reservedGoals,
		`UPDATE tasks SET status='blocked',blocked_reason='needs_input: explain' WHERE goal_id='G-1' AND id='T-2'`,
		`UPDATE tasks SET status='done',merged_commit='published' WHERE goal_id='G-1' AND id='T-1'`,
		`UPDATE tasks SET status='blocked',blocked_reason='closed: withdrawn' WHERE goal_id='G-1' AND id='T-4'`,
		`UPDATE tasks SET status='paused',attempt=2 WHERE goal_id='G-1' AND id='T-3'`,
		`UPDATE run_control SET auto_start=1`,
	} {
		if _, err := s.db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	before, err := s.Tasks(ctx, g)
	if err != nil {
		t.Fatal(err)
	}
	generation := executionCommand(t, s, 0, "project", "start", "")
	checkExecutionSelected(t, s, g, gIDs[0], false, 0)
	checkExecutionSelected(t, s, g, gIDs[3], false, 0)
	checkExecutionSelected(t, s, g, gIDs[1], true, generation)
	checkExecutionSelected(t, s, g, gIDs[2], true, generation)
	generation = executionCommand(t, s, generation, "task", "stop", g+"/"+gIDs[2])
	checkExecutionSelected(t, s, g, gIDs[2], false, generation)
	generation = executionCommand(t, s, generation, "project", "start", "")
	checkExecutionSelected(t, s, g, gIDs[2], true, generation)
	generation = executionCommand(t, s, generation, "project", "stop", "")
	for _, id := range []string{gIDs[1], gIDs[2]} {
		checkExecutionSelected(t, s, g, id, false, generation)
	}
	control, err := s.ExecutionControl(ctx)
	if err != nil || control.AutoStart || control.Generation != generation {
		t.Fatalf("project stop: %+v %v", control, err)
	}
	after, err := s.Tasks(ctx, g)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("selection overwrote lifecycle: %+v %v", after, err)
	}
	checkExecutionSelected(t, s, cmp, cmpIDs[0], true, 19)
	for _, ref := range []graph.TaskRef{{GoalID: DesignGoal, ID: DesignTask}, {GoalID: RetroGoal, ID: RetroTask}} {
		checkExecutionSelected(t, s, ref.GoalID, ref.ID, true, 20)
	}
	for _, target := range []string{cmp + "/" + cmpIDs[0], DesignGoal + "/" + DesignTask} {
		if _, err := s.SelectExecution(ctx, ExecutionRequest{Scope: "task", Action: "stop", Target: target, ExpectedGeneration: generation}); err == nil {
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
	existingGoal, existingIDs := addExecutionGoal(t, s, 1)
	for i := range 8 {
		begin := make(chan struct{})
		type regResult struct {
			goal, task string
			err        error
		}
		registered := make(chan regResult, 1)
		go func() {
			<-begin
			g, ts, err := other.RegisterGoal(context.Background(), graph.Goal{Title: fmt.Sprintf("new-%d", i), Spec: "s"}, []graph.Task{{Title: "a", Spec: "s", Status: graph.ReadyStatus}}, nil)
			var tid string
			if len(ts) > 0 {
				tid = ts[0].ID
			}
			registered <- regResult{g.ID, tid, err}
		}()
		close(begin)
		generation := executionCommand(t, s, int64(i), "project", "start", "")
		res := <-registered
		if res.err != nil {
			t.Fatal(res.err)
		}
		state := executionState(t, s, res.goal, res.task)
		if state.Selected {
			if state.Generation != generation || state.FirstRequestOrder == 0 {
				t.Fatalf("partial snapshot: %+v", state)
			}
		} else if state.Generation != 0 || state.FirstRequestOrder != 0 {
			t.Fatalf("registration changed execution: %+v", state)
		}
		checkExecutionSelected(t, s, existingGoal, existingIDs[0], true, generation)
	}
}

func testExecutionSnapshot(t *testing.T) {
	s, _ := newExecutionStore(t)
	ctx := context.Background()
	g, gIDs := addExecutionGoal(t, s, 2)
	generation := executionCommand(t, s, 0, "project", "start", "")
	// UpdateGoal extends goal-review's prerequisites after the start snapshot.
	data := []byte(fmt.Sprintf(`{"id":%q,"add":[{"title":"new","spec":"new","touches":["g/new"]}],"update":[{"id":%q,"add_deps":[%q]}]}`, g, gIDs[1], gIDs[0]))
	if _, err := s.UpdateGoal(ctx, data, "human"); err != nil {
		t.Fatal(err)
	}
	later, laterIDs := addExecutionGoal(t, s, 1)
	checkExecutionSelected(t, s, g, gIDs[2], true, generation)
	checkExecutionSelected(t, s, g, "T-4", false, 0)
	checkExecutionSelected(t, s, later, laterIDs[0], false, 0)
	if state := executionState(t, s, later, laterIDs[0]); state.FirstRequestOrder != 0 {
		t.Fatalf("registration assigned request order: %+v", state)
	}
	// Retransmission must not recompute a larger snapshot with new work.
	got, err := s.SelectExecution(ctx, ExecutionRequest{Scope: "project", Action: "start"})
	if !errors.Is(err, ErrExecutionGeneration) || got != generation {
		t.Fatalf("stale snapshot request: %d %v", got, err)
	}
	checkExecutionSelected(t, s, g, "T-4", false, 0)
	generation = executionCommand(t, s, generation, "project", "start", "")
	checkExecutionSelected(t, s, g, "T-4", true, generation)
	checkExecutionSelected(t, s, later, laterIDs[0], true, generation)
}

func testExecutionClosure(t *testing.T) {
	s, _ := newExecutionStore(t)
	ctx := context.Background()
	g, gIDs := addExecutionGoal(t, s, 3)
	other, otherIDs := addExecutionGoal(t, s, 1)
	generation := executionCommand(t, s, 0, "task", "start", g+"/"+gIDs[2])
	for _, id := range gIDs[:3] {
		checkExecutionSelected(t, s, g, id, true, generation)
	}
	checkExecutionSelected(t, s, g, gIDs[3], false, 0)
	checkExecutionSelected(t, s, other, otherIDs[0], false, 0)
	generation = executionCommand(t, s, generation, "task", "stop", g+"/"+gIDs[2])
	checkExecutionSelected(t, s, g, gIDs[0], true, 1)
	checkExecutionSelected(t, s, g, gIDs[1], true, 1)
	checkExecutionSelected(t, s, g, gIDs[2], false, generation)
	// A shared prerequisite is not reselected merely because a selected dependent waits for it; its status stays ready.
	generation = executionCommand(t, s, generation, "task", "start", g+"/"+gIDs[2])
	generation = executionCommand(t, s, generation, "task", "stop", g+"/"+gIDs[0])
	checkExecutionSelected(t, s, g, gIDs[2], true, generation-1)
	tasks, err := s.Tasks(ctx, g)
	if err != nil {
		t.Fatal(err)
	}
	refs := graph.ExecutionCandidates(tasks, []graph.Edge{{GoalID: g, From: gIDs[0], To: gIDs[1]}, {GoalID: g, From: gIDs[1], To: gIDs[2]}}, []graph.TaskRef{{GoalID: g, ID: gIDs[1]}, {GoalID: g, ID: gIDs[2]}})
	if len(refs) != 0 {
		t.Fatalf("dependent started without prerequisite: %+v", refs)
	}
	for _, task := range tasks {
		if task.Attempt != 0 || task.Status == graph.Running || task.Status == graph.Paused {
			t.Fatalf("selection changed lifecycle: %+v", task)
		}
	}
	// Cross-Goal edges include only their unfinished closure, not a Goal group.
	if _, err := s.db.Exec("INSERT INTO task_edges VALUES(?,?,?,?)", g, other, otherIDs[0], gIDs[0]); err != nil {
		t.Fatal(err)
	}
	generation = executionCommand(t, s, generation, "goal", "start", g)
	checkExecutionSelected(t, s, other, otherIDs[0], true, generation)
	generation = executionCommand(t, s, generation, "goal", "stop", g)
	checkExecutionSelected(t, s, other, otherIDs[0], true, generation-1)
}

func checkGoalPriority(t *testing.T) {
	s, path := newExecutionStore(t)
	ctx := context.Background()
	ga, gaIDs := addExecutionGoal(t, s, 1)
	gb, gbIDs := addExecutionGoal(t, s, 1)
	other, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	checkGoalPositions(t, other, 0, map[string]int{ga: 0, gb: 0})
	if _, err := other.db.Exec("UPDATE goals SET priority=-1 WHERE id=?", ga); err == nil {
		t.Fatal("priority permits negative values")
	}
	if err := other.Close(); err != nil {
		t.Fatal(err)
	}
	if got, err := s.SetGoalPriority(ctx, []string{gb, ga}, 0); err != nil || got != 1 {
		t.Fatal(got, err)
	}
	checkGoalPositions(t, s, 1, map[string]int{ga: 2, gb: 1})
	checkExecutionSelected(t, s, ga, gaIDs[0], false, 0)
	checkExecutionSelected(t, s, gb, gbIDs[0], false, 0)
	other, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	checkGoalPositions(t, other, 1, map[string]int{ga: 2, gb: 1})
	if got, err := other.SetGoalPriority(ctx, []string{ga}, 1); err != nil || got != 2 {
		t.Fatal(got, err)
	}
	checkGoalPositions(t, s, 2, map[string]int{ga: 1, gb: 0})
	if got, err := s.SetGoalPriority(ctx, nil, 2); err != nil || got != 3 {
		t.Fatal(got, err)
	}
	checkGoalPositions(t, other, 3, map[string]int{ga: 0, gb: 0})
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
	ga, _ := addExecutionGoal(t, s, 1)
	gb, _ := addExecutionGoal(t, s, 1)
	doneG, _ := addExecutionGoal(t, s, 1)
	closedG, _ := addExecutionGoal(t, s, 1)
	cmpG, _ := addExecutionGoal(t, s, 1)
	addExecutionGoal(t, s, 1)
	for _, query := range []string{
		"UPDATE tasks SET status='done' WHERE goal_id='" + doneG + "'",
		"UPDATE tasks SET status='blocked',blocked_reason='closed: withdrawn' WHERE goal_id='" + closedG + "'",
		"UPDATE tasks SET compare='{}' WHERE goal_id='" + cmpG + "'",
	} {
		if _, err := s.db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.SetGoalPriority(ctx, []string{ga, gb}, 0); err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		name     string
		goals    []string
		expected int64
	}{
		{"negative", []string{gb}, -1},
		{"stale", []string{gb}, 0},
		{"unknown", []string{gb, "G-999"}, 1},
		{"reserved", []string{gb, DesignGoal}, 1},
		{"comparison", []string{gb, cmpG}, 1},
		{"done", []string{gb, doneG}, 1},
		{"closed", []string{gb, closedG}, 1},
		{"duplicate", []string{gb, gb}, 1},
	} {
		t.Run(row.name, func(t *testing.T) {
			if _, err := s.SetGoalPriority(ctx, row.goals, row.expected); err == nil {
				t.Fatal("accepted invalid priority list")
			}
			checkGoalPositions(t, s, 1, map[string]int{ga: 1, gb: 2})
		})
	}
	if _, err := s.db.Exec(`CREATE TRIGGER reject_priority BEFORE UPDATE OF command_generation ON run_control BEGIN SELECT RAISE(ABORT,'priority rejected'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetGoalPriority(ctx, []string{gb}, 1); err == nil {
		t.Fatal("expected priority generation write failure")
	}
	checkGoalPositions(t, s, 1, map[string]int{ga: 1, gb: 2})
	if _, err := s.db.Exec("DROP TRIGGER reject_priority"); err != nil {
		t.Fatal(err)
	}
	if got, err := s.SetGoalPriority(ctx, nil, 1); err != nil || got != 2 {
		t.Fatal(got, err)
	}
	checkGoalPositions(t, s, 2, map[string]int{ga: 0, gb: 0})
	if _, err := s.db.Exec("UPDATE run_control SET command_generation=?", int64(math.MaxInt64)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetGoalPriority(ctx, nil, math.MaxInt64); !errors.Is(err, ErrExecutionSequenceFull) {
		t.Fatal(err)
	}
	checkGoalPositions(t, s, math.MaxInt64, map[string]int{ga: 0, gb: 0})
}

func checkGoalPriorityEnd(t *testing.T) {
	for _, ending := range []string{"done", "closed", "unranked", "overflow"} {
		t.Run(ending, func(t *testing.T) { checkPriorityEnding(t, ending) })
	}
}

func checkPriorityEnding(t *testing.T, ending string) {
	s, _ := newExecutionStore(t)
	ctx := context.Background()
	g, ids := addExecutionGoal(t, s, 2)
	generation := int64(0)
	if ending != "unranked" {
		var err error
		generation, err = s.SetGoalPriority(ctx, []string{g}, 0)
		if err != nil {
			t.Fatal(err)
		}
	}
	if ending == "overflow" {
		if _, err := s.db.Exec("UPDATE run_control SET command_generation=?", int64(math.MaxInt64)); err != nil {
			t.Fatal(err)
		}
		if _, err := s.CloseGoal(ctx, g, "withdrawn", "human"); !errors.Is(err, ErrExecutionSequenceFull) {
			t.Fatal(err)
		}
		checkGoalPositions(t, s, math.MaxInt64, map[string]int{g: 1})
		tasks, err := s.Tasks(ctx, g)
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
		checkPriorityDone(t, s, g, ids, generation)
		return
	}
	if _, err := s.CloseGoal(ctx, g, "withdrawn", "human"); err != nil {
		t.Fatal(err)
	}
	if ending != "unranked" {
		generation++
	}
	checkGoalPositions(t, s, generation, map[string]int{g: 0})
	if err := s.Reopen(ctx, graph.TaskRef{GoalID: g, ID: ids[0]}, "human"); err != nil {
		t.Fatal(err)
	}
	checkGoalPositions(t, s, generation+1, map[string]int{g: 0})
}

func checkPriorityDone(t *testing.T, s *Store, g string, ids []string, generation int64) {
	ctx := context.Background()
	for i, id := range ids {
		ref := graph.TaskRef{GoalID: g, ID: id}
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
		if i == len(ids)-1 {
			want = 0
			generation++
		}
		checkGoalPositions(t, s, generation, map[string]int{g: want})
	}
}
