package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func executionProject(t *testing.T) string {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(filepath.Dir(filepath.Dir(wd)), ".theora")
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	dir, err := os.MkdirTemp(root, "execution-schema-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	return filepath.Join(dir, "core.sqlite3")
}

func TestExecutionActivation(t *testing.T) {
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

func TestExecutionParentReset(t *testing.T) {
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

func testExecutionResetInactive(t *testing.T) {
	s, _ := newExecutionStore(t)
	ctx := context.Background()
	if _, err := s.db.Exec("UPDATE run_control SET execution_contract=0,command_generation=3"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ResetExecution(ctx); !errors.Is(err, ErrExecutionContractInactive) {
		t.Fatal("reset activated preparation", err)
	}
	control, err := s.ExecutionControl(ctx)
	if err != nil || control.Contract != 0 || control.Generation != 3 {
		t.Fatal(control, err)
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

func TestExecutionParentResetRollback(t *testing.T) {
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

func executionOldStore(t *testing.T, path string) *Store {
	definition := strings.Replace(schema, ",'paused'", "", 1)
	for _, line := range strings.Split(schema, "\n") {
		if strings.Contains(line, "execution_selected") || strings.Contains(line, "command_generation") || strings.Contains(line, "first_request_order") || strings.Contains(line, "execution_contract") || strings.Contains(line, "auto_start") {
			definition = strings.Replace(definition, line+"\n", "", 1)
		}
	}
	definition = strings.Replace(definition, "  target TEXT NOT NULL DEFAULT '',\n", "  target TEXT NOT NULL DEFAULT '');\n", 1)
	return runsStoreWithDefinition(t, path, "native", definition)
}

// Old-schema fixtures cannot use today's registration writer, which requires
// prepared execution columns. Seed the same graph directly without upgrading it.
func seedOldExecutionTasks(t *testing.T, s *Store) graph.TaskRef {
	at := "2026-10-15T01:00:00Z"
	if _, err := s.db.Exec(`INSERT INTO goals(id,title,spec,seq,created_at) VALUES('g','goal','spec',1,?)`, at); err != nil {
		t.Fatal(err)
	}
	for i, task := range []struct{ id, title, spec, status, touches string }{
		{"a", "first", "a spec", "ready", `["core/graph/"]`},
		{"b", "second", "b spec", "pending", `[]`},
		{"goal-review", "Goal 전체 리뷰", "이 Goal이 main에 넣은 변경 전체를 Goal의 목적·설계와 대조한 Goal 리뷰의 지적을 고친다.", "pending", `["core/graph/"]`},
	} {
		if _, err := s.db.Exec(`INSERT INTO tasks(goal_id,id,title,spec,status,touches,seq,created_at,updated_at) VALUES('g',?,?,?,?,?,?,?,?)`, task.id, task.title, task.spec, task.status, task.touches, i+1, at, at); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.db.Exec(`INSERT INTO task_edges VALUES('g','g','a','b'),('g','g','a','goal-review'),('g','g','b','goal-review')`); err != nil {
		t.Fatal(err)
	}
	return graph.TaskRef{GoalID: "g", ID: "a"}
}

func TestExecutionSchema(t *testing.T) {
	t.Run("concurrent opens preserve data", testExecutionConcurrent)
	t.Run("rollback restores schema and rows", testExecutionRollback)
	t.Run("contract zero and one", testExecutionContracts)
}

func testExecutionConcurrent(t *testing.T) {
	path := executionProject(t)
	s := executionOldStore(t, path)
	ctx := context.Background()
	ref := seedOldExecutionTasks(t, s)
	id, reviewID := seedExecutionRecords(t, s)
	beforeTasks, err := s.Tasks(ctx, "g")
	if err != nil {
		t.Fatal(err)
	}
	beforeRun, err := s.Runs(ctx, ref, nil)
	if err != nil {
		t.Fatal(err)
	}
	var beforeRowID int
	if err := s.db.QueryRow("SELECT rowid FROM tasks WHERE id='a'").Scan(&beforeRowID); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	openExecutionPair(t, path)
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	afterTasks, err := s.Tasks(ctx, "g")
	if err != nil || !reflect.DeepEqual(beforeTasks, afterTasks) {
		t.Fatalf("tasks changed: %+v, %v", afterTasks, err)
	}
	afterRun, err := s.Runs(ctx, ref, nil)
	if err != nil || !reflect.DeepEqual(afterRun, beforeRun) {
		t.Fatalf("run changed: %+v, %v", afterRun, err)
	}
	checkExecutionReferences(t, s, id, beforeRowID)
	checkExecutionReads(t, s, afterTasks, reviewID)
}

func seedExecutionRecords(t *testing.T, s *Store) (int64, int64) {
	ctx := context.Background()
	for _, query := range []string{
		"UPDATE tasks SET rowid=rowid+10",
		"UPDATE tasks SET status='running',attempt=2,brief='{}',allowed='[\"core/store\"]' WHERE id='a'",
		"UPDATE tasks SET status='done',merged_commit='abc' WHERE id='b'",
		"UPDATE tasks SET status='ready' WHERE id='goal-review'",
		"INSERT INTO run_control(id,mode,target) VALUES(1,'until','g')",
		"CREATE INDEX task_title ON tasks(title)",
		"CREATE TRIGGER task_title_check BEFORE UPDATE OF title ON tasks WHEN NEW.title='' BEGIN SELECT RAISE(ABORT,'empty title'); END",
	} {
		if _, err := s.db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Date(2026, 10, 15, 1, 0, 0, 0, time.UTC)
	seedExecutionFinishedRun(t, s, at)
	id, err := s.StartRun(ctx, Run{GoalID: "g", TaskID: "a", Attempt: 2, Round: 3, Stage: "implement", StartedAt: at, Worktree: "owned", BaseCommit: "base"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(ctx, id, "note", `{"saved":"data"}`, at); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO goals(id,title,spec,seq,created_at) VALUES('review-goal','','',2,?);
		INSERT INTO tasks(goal_id,id,title,spec,status,seq,created_at,updated_at) VALUES('review-goal','goal-review','','','ready',4,?,?)`, timestamp(at), timestamp(at), timestamp(at)); err != nil {
		t.Fatal(err)
	}
	reviewID, _, err := s.StartGoalReviewRun(ctx, "review-goal", "goal-review", DesignHash(""), at)
	if err != nil || reviewID == 0 {
		t.Fatalf("review %d: %v", reviewID, err)
	}
	return id, reviewID
}

func seedExecutionFinishedRun(t *testing.T, s *Store, at time.Time) {
	ctx := context.Background()
	id, err := s.StartRun(ctx, Run{GoalID: "g", TaskID: "a", Attempt: 1, Round: 2, Stage: "gate", StartedAt: at, Worktree: "saved-tree", BaseCommit: "saved-base", CandidateCommit: "candidate"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(ctx, id, "succeeded", "", `{"commands":[0]}`, Usage{Input: 7, CachedInput: 3, Output: 5}, at); err != nil {
		t.Fatal(err)
	}
}

func openExecutionPair(t *testing.T, path string) {
	start, results := make(chan struct{}), make(chan error, 2)
	for range 2 {
		go func() {
			<-start
			opened, err := Open(path)
			if err == nil {
				err = opened.Close()
			}
			results <- err
		}()
	}
	close(start)
	for range 2 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
}

func checkExecutionReads(t *testing.T, s *Store, afterTasks []graph.Task, reviewID int64) {
	ctx := context.Background()
	control, err := s.RunControl(ctx)
	if err != nil || control != (RunControl{Mode: ControlUntil, Target: "g"}) {
		t.Fatalf("control changed: %+v, %v", control, err)
	}
	for _, task := range afterTasks {
		state, err := s.TaskExecution(ctx, graph.TaskRef{GoalID: task.GoalID, ID: task.ID})
		want := TaskExecution{}
		if err != nil || state != want {
			t.Fatalf("task execution %+v, %v want %+v", state, err, want)
		}
	}
	state, err := s.TaskExecution(ctx, graph.TaskRef{GoalID: "review-goal", ID: "goal-review"})
	if err != nil || state != (TaskExecution{GoalReviewRunID: reviewID}) {
		t.Fatalf("background state %+v: %v", state, err)
	}
}

func checkExecutionReferences(t *testing.T, s *Store, id int64, rowID int) {
	var got int
	if err := s.db.QueryRow("SELECT rowid FROM tasks WHERE id='a'").Scan(&got); err != nil || got != rowID {
		t.Fatalf("rowid=%d: %v", got, err)
	}
	for _, query := range []string{
		"SELECT COUNT(*) FROM task_edges WHERE goal_id='g'",
		"SELECT COUNT(*) FROM events WHERE run_id=? AND payload='{\"saved\":\"data\"}'",
		"SELECT COUNT(*) FROM sqlite_master WHERE name IN ('task_title','task_title_check','tasks_seq')",
	} {
		args := []any{}
		want := 3
		if strings.Contains(query, "events") {
			args, want = []any{id}, 1
		}
		if err := s.db.QueryRow(query, args...).Scan(&got); err != nil || got != want {
			t.Fatalf("%s = %d want %d: %v", query, got, want, err)
		}
	}
	if err := s.db.QueryRow("PRAGMA foreign_keys").Scan(&got); err != nil || got != 1 {
		t.Fatalf("FK=%d: %v", got, err)
	}
	rows, err := s.db.Query("PRAGMA foreign_key_check")
	if err != nil {
		t.Fatal(err)
	}
	if rows.Next() {
		t.Error("foreign key violation")
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		"DELETE FROM tasks WHERE id='a'", // edges and run references must still bind.
		"UPDATE tasks SET title='' WHERE id='a'",
		"UPDATE tasks SET status='invalid' WHERE id='a'",
		"UPDATE tasks SET command_generation=-1 WHERE id='a'",
		"UPDATE tasks SET execution_selected=2 WHERE id='a'",
		"UPDATE goals SET first_request_order=-1 WHERE id='g'",
		"UPDATE run_control SET auto_start=2",
		"UPDATE run_control SET execution_contract=2",
		"UPDATE run_control SET command_generation=-1",
	} {
		if _, err := s.db.Exec(query); err == nil {
			t.Fatalf("constraint lost: %s", query)
		}
	}
}

func testExecutionRollback(t *testing.T) {
	s := executionOldStore(t, executionProject(t))
	ref := seedOldExecutionTasks(t, s)
	// Fail FK validation after the columns, copy, DROP, rename and index rebuild.
	// The whole transaction must restore the original DB, including the bad edge.
	if _, err := s.db.Exec("CREATE INDEX task_title ON tasks(title); PRAGMA foreign_keys=OFF; INSERT INTO task_edges VALUES('g','g','absent','a'); PRAGMA foreign_keys=ON"); err != nil {
		t.Fatal(err)
	}
	before := executionDefinitions(t, s)
	beforeTasks, err := s.Tasks(context.Background(), "g")
	if err != nil {
		t.Fatal(err)
	}
	if err := ensureExecutionSchema(s.db); err == nil {
		t.Fatal("injected rebuild failure succeeded")
	}
	if after := executionDefinitions(t, s); !reflect.DeepEqual(before, after) {
		t.Fatalf("partial schema: %v -> %v", before, after)
	}
	afterTasks, err := s.Tasks(context.Background(), "g")
	if err != nil || !reflect.DeepEqual(beforeTasks, afterTasks) {
		t.Fatalf("rollback changed rows %+v: %v", afterTasks, err)
	}
	if _, err := s.Task(context.Background(), ref); err != nil {
		t.Fatal(err)
	}
	var fk int
	if err := s.db.QueryRow("PRAGMA foreign_keys").Scan(&fk); err != nil || fk != 1 {
		t.Fatalf("FK after failure=%d: %v", fk, err)
	}
	var count int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM task_edges WHERE from_task='absent'").Scan(&count); err != nil || count != 1 {
		t.Fatalf("bad edge changed: %d %v", count, err)
	}
	if _, err := s.db.Exec("DELETE FROM task_edges WHERE from_task='absent'"); err != nil {
		t.Fatal(err)
	}
	if err := ensureExecutionSchema(s.db); err != nil {
		t.Fatal(err)
	}
	if err := ensureExecutionSchema(s.db); err != nil {
		t.Fatal(err)
	}
}

func executionDefinitions(t *testing.T, s *Store) []string {
	rows, err := s.db.Query("SELECT sql FROM sqlite_master WHERE sql IS NOT NULL ORDER BY name")
	if err != nil {
		t.Fatal(err)
	}
	var result []string
	for rows.Next() {
		var statement string
		if err := rows.Scan(&statement); err != nil {
			t.Fatal(err)
		}
		result = append(result, statement)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		t.Fatal(err)
	}
	return result
}

func testExecutionContracts(t *testing.T) {
	path := executionProject(t)
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	ref := addTasks(t, s)
	c, err := s.ExecutionControl(ctx)
	if err != nil || c != (ExecutionControl{Supported: true}) {
		t.Fatalf("fresh control %+v: %v", c, err)
	}
	task, err := s.Task(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := graph.Next(task, graph.Event{Kind: graph.AttemptStarted})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyTransition(ctx, ref, tr, time.Now()); err != nil {
		t.Fatal(err)
	}
	task, err = s.Task(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	tr, err = graph.Next(task, graph.Event{Kind: graph.UserStopped})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyTransition(ctx, ref, tr, time.Now()); !errors.Is(err, graph.ErrTransitionNotAllowed) {
		t.Fatalf("contract 0 paused: %v", err)
	}
	checkExecutionActivated(t, s, ref, tr)
	checkExecutionReviewStop(t, s)
	checkExecutionReopen(t, path, s)
}

func checkExecutionActivated(t *testing.T, s *Store, ref graph.TaskRef, tr graph.Transition) {
	ctx := context.Background()
	if _, err := s.db.Exec("INSERT INTO run_control(id,mode,execution_contract,auto_start,command_generation) VALUES(1,'running',1,1,7); UPDATE goals SET first_request_order=3 WHERE id='g'; UPDATE tasks SET execution_selected=1,command_generation=7 WHERE id='a'"); err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyTransition(ctx, ref, tr, time.Now()); err != nil {
		t.Fatal(err)
	}
	state, err := s.TaskExecution(ctx, ref)
	if err != nil || state != (TaskExecution{Selected: true, Generation: 7, FirstRequestOrder: 3}) {
		t.Fatalf("state=%+v: %v", state, err)
	}
	c, err := s.ExecutionControl(ctx)
	if err != nil || c != (ExecutionControl{Supported: true, Contract: 1, AutoStart: true, Generation: 7}) {
		t.Fatalf("control=%+v: %v", c, err)
	}
	if _, err := s.TaskExecution(ctx, graph.TaskRef{GoalID: "missing", ID: "missing"}); !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("missing task: %v", err)
	}
	task, err := s.Task(ctx, ref)
	if err != nil || task.Status != graph.Paused || task.Attempt != 1 {
		t.Fatalf("paused %+v: %v", task, err)
	}
	tr, err = graph.Next(task, graph.Event{Kind: graph.ExecutionStarted, AllDependenciesDone: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyTransition(ctx, ref, tr, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func checkExecutionReviewStop(t *testing.T, s *Store) {
	ctx := context.Background()
	// A ready attempt 0 review without a live review run cannot be paused.
	review := graph.TaskRef{GoalID: "g", ID: "goal-review"}
	if _, err := s.db.Exec("UPDATE tasks SET status='ready' WHERE id='goal-review'"); err != nil {
		t.Fatal(err)
	}
	task, err := s.Task(ctx, review)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := graph.Next(task, graph.Event{Kind: graph.UserStopped, GoalReviewRunning: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyTransition(ctx, review, tr, time.Now()); !errors.Is(err, graph.ErrTransitionNotAllowed) {
		t.Fatalf("idle review paused: %v", err)
	}
	checkExecutionReviewCycle(t, s, review)
}

func checkExecutionReviewCycle(t *testing.T, s *Store, ref graph.TaskRef) {
	ctx := context.Background()
	if _, err := s.db.Exec("UPDATE tasks SET execution_selected=1 WHERE id='goal-review'"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("UPDATE tasks SET status='done',merged_commit='published' WHERE id IN ('a','b')"); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 10, 15, 1, 0, 0, 0, time.UTC)
	id, _, err := s.StartGoalReviewRun(ctx, ref.GoalID, ref.ID, DesignHash(""), at)
	if err != nil || id == 0 {
		t.Fatalf("start review %d: %v", id, err)
	}
	for _, event := range []graph.Event{{Kind: graph.UserStopped, GoalReviewRunning: true}, {Kind: graph.ExecutionStarted, AllDependenciesDone: true}} {
		task, err := s.Task(ctx, ref)
		if err != nil {
			t.Fatal(err)
		}
		tr, err := graph.Next(task, event)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.ApplyTransition(ctx, ref, tr, at); err != nil {
			t.Fatal(err)
		}
		after, err := s.Task(ctx, ref)
		if err != nil || after.Status != tr.To || after.Attempt != 0 {
			t.Fatalf("review became attempt: %+v %v", after, err)
		}
	}
	// Leave a stopped review in storage for the reopen preservation assertion.
	task, err := s.Task(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := graph.Next(task, graph.Event{Kind: graph.UserStopped, GoalReviewRunning: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyTransition(ctx, ref, tr, at); err != nil {
		t.Fatal(err)
	}
}

func checkExecutionReopen(t *testing.T, path string, s *Store) {
	ctx := context.Background()
	before, err := s.Tasks(ctx, "g")
	if err != nil {
		t.Fatal(err)
	}
	r, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	after, err := r.Tasks(ctx, "g")
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("reopen changed Tasks %+v: %v", after, err)
	}
	c, err := r.ExecutionControl(ctx)
	if err != nil || c != (ExecutionControl{Supported: true, Contract: 1, AutoStart: true, Generation: 7}) {
		t.Fatalf("reopen control %+v: %v", c, err)
	}
	state, err := r.TaskExecution(ctx, graph.TaskRef{GoalID: "g", ID: "a"})
	if err != nil || state != (TaskExecution{Selected: true, Generation: 7, FirstRequestOrder: 3}) {
		t.Fatalf("reopen state %+v: %v", state, err)
	}
}
