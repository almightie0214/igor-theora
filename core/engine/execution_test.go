package engine

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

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

func TestExecutionAdmission(t *testing.T) {
	t.Parallel()
	t.Run("G5 then project with slots touches and dependencies", testExecutionOrder)
	t.Run("paused and continued do not jump earlier requests", testExecutionPaused)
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
	awaitSignal(t, first)
	if f.e.active[taskKey{"g2", "later"}] != nil {
		t.Fatal("G5 lost initial request order")
	}
	f.e.deps.Limits.MaxParallelTasks = 2
	f.tick()
	awaitSignal(t, later)
	if f.e.active[taskKey{"g6", "overlap"}] != nil || f.e.active[taskKey{"g5", "next"}] != nil {
		t.Fatal("touches or dependency bypass")
	}
	// A later independent Goal proceeds while G5's successor waits; no Goal barrier.
	if len(f.e.active) != 2 {
		t.Fatal("slots not filled", len(f.e.active))
	}
	j := f.e.active[taskKey{"g5", "first"}]
	release <- struct{}{}
	awaitAttempt(t, j)
	f.tick()
	awaitSignal(t, next)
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
	for _, paused := range []bool{true, false} {
		name := "paused"
		if !paused {
			name = "continued"
		}
		t.Run(name, func(t *testing.T) { testExecutionWaiting(t, paused) })
	}
}

func testExecutionWaiting(t *testing.T, paused bool) {
	t.Parallel()
	f := newFixture(t, controlTasks("old"), nil)
	entered, _ := holdControlTask(f, "old")
	f.tick()
	awaitSignal(t, entered)
	j := f.e.active[taskKey{"g1", "old"}]
	j.cancel()
	awaitAttempt(t, j)
	if err := f.e.collect(f.ctx); err != nil {
		t.Fatal(err)
	}
	activateExecution(t, f)
	// Keep the interrupted attempt and its worktree, but model completed stop
	// confirmation here. Cancellation/cleanup wiring belongs to task-stop.
	f.transition("old", graph.Event{Kind: graph.AttemptStarted})
	a, err := f.e.restartAttempt(f.ctx, f.task("old"))
	if err != nil {
		t.Fatal(err)
	}
	f.e.continued[taskKey{"g1", "old"}] = a
	if paused {
		f.transition("old", graph.Event{Kind: graph.UserStopped})
	}
	addExecutionGoal(t, f, "g5", controlTasks("new"), nil)
	selectExecution(t, f, "goal", "start", "g5")
	selectExecution(t, f, "project", "start", "")
	f.e.deps.Limits.MaxParallelTasks = 1
	fresh, freshRelease := holdControlTask(f, "new")
	old, _ := holdControlTask(f, "old")
	f.tick()
	awaitSignal(t, fresh)
	if paused && f.task("old").Status != graph.Paused {
		t.Fatal("paused inflated before dispatch", f.task("old"))
	}
	if f.e.active[taskKey{"g1", "old"}] != nil {
		t.Fatal("old work jumped earlier request")
	}
	selectExecution(t, f, "task", "stop", "g1/old")
	j = f.e.active[taskKey{"g5", "new"}]
	freshRelease <- struct{}{}
	awaitAttempt(t, j)
	f.tick()
	if f.e.active[taskKey{"g1", "old"}] != nil {
		t.Fatal("deselected waiting task restarted")
	}
	selectExecution(t, f, "task", "start", "g1/old")
	f.tick()
	awaitSignal(t, old)
	if f.task("old").Status != graph.Running || f.task("old").Attempt != 1 {
		t.Fatal("paused attempt not continued", f.task("old"))
	}
}

func testExecutionOlderPaused(t *testing.T) {
	t.Parallel()
	f := newFixture(t, controlTasks("old"), nil)
	activateExecution(t, f)
	selectExecution(t, f, "goal", "start", "g1")
	entered, _ := holdControlTask(f, "old")
	f.tick()
	awaitSignal(t, entered)
	j := f.e.active[taskKey{"g1", "old"}]
	j.cancel()
	awaitAttempt(t, j)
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
	awaitSignal(t, old)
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
	awaitSignal(t, active)
	j := f.e.active[taskKey{"g1", "active"}]
	selectExecution(t, f, "goal", "start", "g5")
	f.tick()
	if f.e.active[taskKey{"g1", "active"}] != j || len(f.e.active) != 1 {
		t.Fatal("active task preempted or slot bypassed")
	}
}

func TestExecutionAncillaryIsolation(t *testing.T) {
	t.Parallel()
	for _, action := range []string{"answer", "retry"} {
		t.Run(action, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			f.deps.Limits.MaxAttempts = 1
			f.e = New(f.deps)
			activateExecution(t, f)
			selectExecution(t, f, "project", "start", "")
			f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
				if action == "answer" {
					return response(toolCall("ask_user", map[string]any{"question": "Which format?"})), nil
				}
				return response(toolCall("submit", map[string]any{"summary": "No edits", "tests_run": []string{}})), nil
			})
			entered, release := make(chan struct{}, 1), make(chan struct{})
			f.provider.set("t1/maestro", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
				requireText(t, requestText(req), "status: blocked")
				entered <- struct{}{}
				select {
				case <-release:
				case <-ctx.Done():
					return codex.Response{}, ctx.Err()
				}
				if action == "answer" {
					return response(toolCall("answer", map[string]any{"text": "Text"})), nil
				}
				return response(toolCall("retry", map[string]any{"reason": "Try again"})), nil
			})
			f.until(func() bool { return f.e.maestro != nil })
			awaitSignal(t, entered)
			selectExecution(t, f, "project", "stop", "")
			close(release)
			f.until(func() bool { return f.task("t1").Status == graph.ReadyStatus && f.e.maestro == nil })
			for i := 0; i < 3; i++ {
				f.tick()
			}
			state, err := f.db.TaskExecution(f.ctx, graph.TaskRef{GoalID: "g1", ID: "t1"})
			runs := runsAt(f.runs("t1"), "maestro")
			if err != nil || state.Selected || f.provider.count("t1/implementer") != 1 || len(runs) != 1 || runs[0].Status != "succeeded" {
				t.Fatal("action bypassed stop", state, err, runs)
			}
		})
	}
	t.Run("design and briefing", testExecutionRoles)
	t.Run("comparison", testExecutionComparison)
	t.Run("comparison stop during dispatch", testExecutionCompareStop)
}

func testExecutionRoles(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	f.write(".theora/roles/briefer/agent.md", strings.Repeat("Report facts and forward instructions unchanged. ", 100))
	f.deps.Roles.Briefer = Role{Provider: "codex", Model: "briefer", ContextTokens: 166667}
	f.e = New(f.deps)
	activateExecution(t, f)
	selectExecution(t, f, "project", "stop", "")
	design, brief := make(chan struct{}, 1), make(chan struct{}, 1)
	f.provider.set("/designer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		design <- struct{}{}
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	f.provider.set("/briefer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		brief <- struct{}{}
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	queueDesign(t, f, 0, "Design while tasks are stopped")
	queueBrief(t, f)
	f.tick()
	awaitSignal(t, design)
	awaitSignal(t, brief)
	if !f.e.ctl.ancillary() {
		t.Fatal("all ancillary roles disabled")
	}
}

func testExecutionCompareStop(t *testing.T) {
	t.Parallel()
	for _, before := range []bool{true, false} {
		name := "between arms"
		if before {
			name = "before dispatch"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newCompareFixture(t, "t1", "t2", "t3", "t4")
			activateExecution(t, f)
			for _, stopped := range []bool{true, false} {
				if _, err := f.db.SetGoalStopped(f.ctx, f.goalID, stopped); err != nil {
					t.Fatal(err)
				}
			}
			a, b := holdCompareArm(f, "t1"), holdCompareArm(f, "t2")
			stop := func() {
				changed, err := f.db.SetGoalStopped(f.ctx, f.goalID, true)
				if err != nil || !changed {
					t.Fatal("comparison stop", changed, err)
				}
			}
			if before {
				if err := f.e.readControl(f.ctx); err != nil {
					t.Fatal(err)
				}
				ready, err := f.e.ready(f.ctx)
				if err != nil {
					t.Fatal(err)
				}
				candidates, _ := f.e.controlCandidates(ready, nil)
				stop()
				if err := f.e.startCandidates(f.ctx, ready, candidates, 4); err != nil {
					t.Fatal(err)
				}
				checkCompareStates(t, f)
			} else {
				f.e.deps.Limits.MaxParallelTasks = 4
				f.e.afterGroupArm = func(r graph.TaskRef) {
					if r.ID == "t1" {
						checkCompareStates(t, f, "t1")
						stop()
					}
				}
				f.tick()
				checkCompareStates(t, f, "t1", "t2")
				if t.Failed() {
					return
				}
			}
			for _, id := range []string{"t1", "t2", "t3", "t4"} {
				state, err := f.db.TaskExecution(f.ctx, graph.TaskRef{GoalID: f.goalID, ID: id})
				if err != nil || state.Selected {
					t.Fatal("stop did not persist", id, state, err)
				}
			}
			close(a)
			close(b)
			if !before {
				f.until(func() bool { return f.task("t1").Status == graph.Done && f.task("t2").Status == graph.Done })
				checkCompareDone(t, f, "t1", f.base, f.base)
				checkCompareDone(t, f, "t2", f.base, f.base)
			}
			f.tick()
			checkCompareStates(t, f)
			if f.task("t3").Attempt != 0 || f.task("t4").Attempt != 0 {
				t.Fatal("later pair started after stop")
			}
		})
	}
}

func testExecutionComparison(t *testing.T) {
	t.Parallel()
	f := newCompareFixture(t, "t1", "t2")
	activateExecution(t, f)
	f.tick()
	checkCompareStates(t, f)
	// The comparison adapter writes its own Task selection, not project scope.
	executionSQL(t, f, "UPDATE tasks SET execution_selected=1 WHERE goal_id=? AND id='t1'", f.goalID)
	f.tick()
	checkCompareStates(t, f)
	executionSQL(t, f, "UPDATE tasks SET execution_selected=1 WHERE goal_id=?", f.goalID)
	selectExecution(t, f, "project", "start", "")
	selectExecution(t, f, "project", "stop", "")
	a, b := holdCompareArm(f, "t1"), holdCompareArm(f, "t2")
	f.e.deps.Limits.MaxParallelTasks = 1
	f.tick()
	checkCompareStates(t, f)
	f.e.deps.Limits.MaxParallelTasks = 2
	f.tick()
	checkCompareStates(t, f, "t1", "t2")
	selectExecution(t, f, "project", "stop", "")
	f.tick()
	checkCompareStates(t, f, "t1", "t2")
	f.until(func() bool { return f.provider.count("t1/arm-a") > 0 && f.provider.count("t2/arm-a") > 0 })
	// A comparison stop drains already-started arms even across a process
	// interruption. It must not inherit ordinary Task stop semantics.
	executionSQL(t, f, "UPDATE tasks SET execution_selected=0 WHERE goal_id=?", f.goalID)
	for _, id := range []string{"t1", "t2"} {
		j := f.e.active[taskKey{f.goalID, id}]
		j.cancel()
		awaitAttempt(t, j)
	}
	if err := f.e.collect(f.ctx); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"t1", "t2"} {
		f.transition(id, graph.Event{Kind: graph.AttemptStarted})
		prior, err := f.e.restartAttempt(f.ctx, f.task(id))
		if err != nil || prior == nil {
			t.Fatal("comparison continuation missing", err)
		}
		f.e.continued[taskKey{f.goalID, id}] = prior
	}
	f.tick()
	checkCompareStates(t, f, "t1", "t2")
	close(a)
	close(b)
	f.done()
	checkCompareDone(t, f, "t1", f.base, f.base)
	checkCompareDone(t, f, "t2", f.base, f.base)
}
