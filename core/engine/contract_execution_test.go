package engine

import (
	"database/sql"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"path/filepath"
	"testing"
)

func caseExecutionAdmission(t *testing.T) {
	t.Parallel()
	t.Run("G5 then project with slots touches and dependencies", testExecutionOrder)
	t.Run("paused does not jump earlier requests", testExecutionPaused)
	t.Run("process continued precedes same-rank longer chain", func(t *testing.T) { testExecutionContinued(t, false) })
	t.Run("higher-rank new task precedes process continued", func(t *testing.T) { testExecutionContinued(t, true) })
	t.Run("active is not preempted", testExecutionActive)
	t.Run("earlier paused task precedes new work", testExecutionOlderPaused)
}

func testExecutionOrder(t *testing.T) {
	t.Parallel()
	f := newFixture(t, nil, nil)
	addExecutionGoal(t, f, "g2", controlTasks("later"), nil)
	addExecutionGoal(t, f, "g5", []graph.Task{{ID: "first", Touches: []string{"same.txt"}}, {ID: "next", Touches: []string{"next.txt"}}}, []graph.Edge{{From: "first", To: "next"}})
	addExecutionGoal(t, f, "g6", []graph.Task{{ID: "overlap", Touches: []string{"same.txt"}}}, nil)
	activateExecution(t, f)
	selectExecution(t, f, "goal", "start", "g5")
	selectExecution(t, f, "project", "start", "")
	first, release := holdControlTask(f, "first")
	later, _ := holdControlTask(f, "later")
	holdControlTask(f, "overlap")
	next, _ := holdControlTask(f, "next")
	f.e.deps.Limits.MaxParallelTasks = 1
	f.tick()
	awaitSignal(t, f.waitCtx, first)
	if f.e.active[taskKey{"g2", "later"}] != nil {
		t.Fatal("G5 lost initial request order")
	}
	f.e.deps.Limits.MaxParallelTasks = 2
	f.tick()
	awaitSignal(t, f.waitCtx, later)
	if f.e.active[taskKey{"g6", "overlap"}] != nil || f.e.active[taskKey{"g5", "next"}] != nil {
		t.Fatal("touches or dependency bypass")
	}

	if len(f.e.active) != 2 {
		t.Fatal("slots not filled", len(f.e.active))
	}
	j := f.e.active[taskKey{"g5", "first"}]
	release <- struct{}{}
	awaitAttempt(f, j)
	f.tick()
	awaitSignal(t, f.waitCtx, next)
	if f.e.active[taskKey{"g6", "overlap"}] != nil {
		t.Fatal("slot limit exceeded")
	}
	state, err := f.db.TaskExecution(f.ctx, graph.TaskRef{GoalID: "g5", ID: "next"})
	if err != nil || state.FirstRequestOrder != 1 {
		t.Fatal("successor lost first request", state, err)
	}
}

func testExecutionPaused(t *testing.T) {
	t.Parallel()
	f := newFixture(t, controlTasks("old"), nil)
	entered, _ := holdControlTask(f, "old")
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	j := f.e.active[taskKey{"g1", "old"}]
	j.cancel()
	awaitAttempt(f, j)
	if err := f.e.collect(f.ctx); err != nil {
		t.Fatal(err)
	}
	activateExecution(t, f)

	f.transition("old", graph.Event{Kind: graph.AttemptStarted})
	a, err := f.e.restartAttempt(f.ctx, f.task("old"))
	if err != nil {
		t.Fatal(err)
	}
	f.e.continued[taskKey{"g1", "old"}] = a
	f.transition("old", graph.Event{Kind: graph.UserStopped})
	addExecutionGoal(t, f, "g5", controlTasks("new"), nil)
	selectExecution(t, f, "goal", "start", "g5")
	selectExecution(t, f, "project", "start", "")
	f.e.deps.Limits.MaxParallelTasks = 1
	fresh, freshRelease := holdControlTask(f, "new")
	old, _ := holdControlTask(f, "old")
	f.tick()
	awaitSignal(t, f.waitCtx, fresh)
	if f.task("old").Status != graph.Paused {
		t.Fatal("paused inflated before dispatch", f.task("old"))
	}
	if f.e.active[taskKey{"g1", "old"}] != nil {
		t.Fatal("old work jumped earlier request")
	}
	selectExecution(t, f, "task", "stop", "g1/old")
	j = f.e.active[taskKey{"g5", "new"}]
	freshRelease <- struct{}{}
	awaitAttempt(f, j)
	f.tick()
	if f.e.active[taskKey{"g1", "old"}] != nil {
		t.Fatal("deselected waiting task restarted")
	}
	selectExecution(t, f, "task", "start", "g1/old")
	f.tick()
	awaitSignal(t, f.waitCtx, old)
	if f.task("old").Status != graph.Running || f.task("old").Attempt != 1 {
		t.Fatal("paused attempt not continued", f.task("old"))
	}
}

func testExecutionContinued(t *testing.T, higherRank bool) {
	t.Parallel()
	f := newFixture(t, []graph.Task{{ID: "old", Touches: []string{"same.txt"}}}, nil)
	entered, _ := holdControlTask(f, "old")
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	first := runsAt(f.runs("old"), "implement")[0]
	j := f.e.active[taskKey{"g1", "old"}]
	j.cancel()
	awaitAttempt(f, j)
	if err := f.e.collect(f.ctx); err != nil {
		t.Fatal(err)
	}
	activateExecution(t, f)
	f.transition("old", graph.Event{Kind: graph.AttemptStarted})
	a, err := f.e.restartAttempt(f.ctx, f.task("old"))
	if err != nil || a == nil {
		t.Fatal("missing continued attempt", err)
	}
	f.e.continued[taskKey{"g1", "old"}] = a
	addExecutionGoal(t, f, "g5", []graph.Task{{ID: "new", Touches: []string{"same.txt"}}, {ID: "next", Touches: []string{"next.txt"}}}, []graph.Edge{{From: "new", To: "next"}})
	selectExecution(t, f, "goal", "start", "g5")
	selectExecution(t, f, "goal", "start", "g1")
	if higherRank {
		setSchedulingPriority(t, f, []string{"g5"})
	}
	old, _ := holdControlTask(f, "old")
	fresh, _ := holdControlTask(f, "new")
	f.e.deps.Limits.MaxParallelTasks = 2
	f.tick()
	want, blocked, started := taskKey{"g1", "old"}, taskKey{"g5", "new"}, old
	if higherRank {
		want, blocked, started = blocked, want, fresh
	}
	if len(f.e.active) != 1 || f.e.active[want] == nil || f.e.active[blocked] != nil {
		t.Fatalf("wrong continued admission: want %v, blocked %v, active %v", want, blocked, f.e.active)
	}
	awaitSignal(t, f.waitCtx, started)
	if !higherRank {
		runs := runsAt(f.runs("old"), "implement")
		if len(runs) != 2 || runs[1].Attempt != first.Attempt || runs[1].Worktree != first.Worktree || f.task("old").Attempt != first.Attempt {
			t.Fatal("continued work did not keep its attempt and worktree", runs, f.task("old"))
		}
	}
}

func testExecutionOlderPaused(t *testing.T) {
	t.Parallel()
	f := newFixture(t, controlTasks("old"), nil)
	activateExecution(t, f)
	selectExecution(t, f, "goal", "start", "g1")
	entered, _ := holdControlTask(f, "old")
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	j := f.e.active[taskKey{"g1", "old"}]
	j.cancel()
	awaitAttempt(f, j)
	if err := f.e.collect(f.ctx); err != nil {
		t.Fatal(err)
	}
	f.transition("old", graph.Event{Kind: graph.AttemptStarted})
	f.transition("old", graph.Event{Kind: graph.UserStopped})
	selectExecution(t, f, "goal", "stop", "g1")
	addExecutionGoal(t, f, "g5", controlTasks("new"), nil)
	selectExecution(t, f, "goal", "start", "g5")
	selectExecution(t, f, "goal", "start", "g1")
	f.e.deps.Limits.MaxParallelTasks = 1
	old, _ := holdControlTask(f, "old")
	holdControlTask(f, "new")
	f.tick()
	awaitSignal(t, f.waitCtx, old)
	if f.e.active[taskKey{"g5", "new"}] != nil || f.task("old").Attempt != 1 {
		t.Fatal("paused task lost original request order")
	}
}

func testExecutionActive(t *testing.T) {
	t.Parallel()
	f := newFixture(t, controlTasks("active"), nil)
	addExecutionGoal(t, f, "g5", controlTasks("selected"), nil)
	activateExecution(t, f)
	selectExecution(t, f, "goal", "start", "g5")
	selectExecution(t, f, "goal", "stop", "g5")
	selectExecution(t, f, "goal", "start", "g1")
	f.e.deps.Limits.MaxParallelTasks = 1
	active, _ := holdControlTask(f, "active")
	holdControlTask(f, "selected")
	f.tick()
	awaitSignal(t, f.waitCtx, active)
	j := f.e.active[taskKey{"g1", "active"}]
	selectExecution(t, f, "goal", "start", "g5")
	f.tick()
	if f.e.active[taskKey{"g1", "active"}] != j || len(f.e.active) != 1 {
		t.Fatal("active task preempted or slot bypassed")
	}
}

func activateExecution(t *testing.T, f *fixture) {
	executionSQL(t, f, "INSERT INTO run_control(id,mode,execution_contract) VALUES(1,'stopped',1) ON CONFLICT(id) DO UPDATE SET execution_contract=1")
}

func selectExecution(t *testing.T, f *fixture, scope, action, target string) {
	c, err := f.db.ExecutionControl(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.SelectExecution(f.ctx, store.ExecutionRequest{Scope: scope, Action: action, Target: target, ExpectedGeneration: c.Generation}); err != nil {
		t.Fatal(err)
	}
}

func addExecutionGoal(t *testing.T, f *fixture, id string, tasks []graph.Task, edges []graph.Edge) {
	for i := range tasks {
		tasks[i].GoalID, tasks[i].Title, tasks[i].Spec = id, tasks[i].ID, "Implement "+tasks[i].ID
		tasks[i].Status = graph.Pending
	}
	for i := range edges {
		edges[i].GoalID = id
	}
	if err := f.db.AddGoal(f.ctx, graph.Goal{ID: id, Title: id, Spec: "Admission"}, tasks, edges); err != nil {
		t.Fatal(err)
	}
}

func executionSQL(t *testing.T, f *fixture, query string, args ...any) {
	db, err := sql.Open("sqlite", filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	if _, err := db.ExecContext(f.ctx, query, args...); err != nil {
		t.Fatal(err)
	}
}
