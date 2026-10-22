package engine

import (
	"context"
	"github.com/almightie0214/igor-theora/core/codex"

	"github.com/almightie0214/igor-theora/core/graph"
	"os"

	"strings"
	"testing"
)

func caseHappyPathSingleTask(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.done()
	task := f.task("t1")
	if task.Attempt != 1 || task.MergedCommit == f.base || f.remoteHead() != task.MergedCommit {
		t.Fatalf("unexpected result %+v", task)
	}
	runs := f.runs("t1")
	if len(runs) != 6 {
		t.Fatalf("want six stages, got %+v", runs)
	}
	events := 0
	for i, stage := range []string{"prepare", "implement", "capture", "gate", "review", "merge"} {
		if runs[i].Stage != stage || runs[i].Status != "succeeded" {
			t.Errorf("run %d: %+v", i, runs[i])
		}
		rows, err := f.db.Events(f.ctx, runs[i].ID)
		if err != nil {
			t.Fatal(err)
		}
		events += len(rows)
	}
	if events == 0 {
		t.Error("no recorded events")
	}
	if _, err := os.Stat(runs[0].Worktree); !os.IsNotExist(err) {
		t.Errorf("task worktree remains: %v", err)
	}
}

func caseDependencyOrder(t *testing.T) {
	t.Parallel()
	t.Run("execution ordering", testSchedulingOrder)
	tasks := []graph.Task{{ID: "t1", Touches: []string{"t1.txt"}}, {ID: "t2", Touches: []string{"t2.txt"}}}
	f := newFixture(t, tasks, []graph.Edge{{From: "t1", To: "t2"}})
	f.done()
	runs := runsAt(f.runs("t2"), "implement")
	if runs[0].BaseCommit != f.task("t1").MergedCommit {
		t.Fatalf("dependent base %s != prerequisite merge %s", runs[0].BaseCommit, f.task("t1").MergedCommit)
	}
}

func testSchedulingOrder(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		name       string
		priorities []string
		deselect   bool
		change     bool
		want       []string
	}{
		{name: "longest chain before earliest request", want: []string{"long"}},
		{name: "priority and cross goal prerequisite", priorities: []string{"high"}, want: []string{"prep", "target"}},
		{name: "smaller rank first", priorities: []string{"high", "long"}, want: []string{"prep"}},
		{name: "priority does not select", priorities: []string{"high"}, deselect: true, want: []string{"long"}},
		{name: "list change at next admission", change: true, want: []string{"long", "prep", "target"}},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			f := schedulingFixture(t)
			if row.deselect {
				selectExecution(t, f, "goal", "stop", "high")
				selectExecution(t, f, "goal", "stop", "before")
			}
			setSchedulingPriority(t, f, row.priorities)
			for i, id := range row.want {
				entered, release := holdControlTask(f, id)
				f.tick()
				if len(f.e.active) != 1 {
					t.Fatalf("expected one dispatch, got %d", len(f.e.active))
				}
				var j *job
				for key, active := range f.e.active {
					if key.task != id {
						t.Fatalf("started %s/%s; want %s", key.goal, key.task, id)
					}
					j = active
				}
				awaitSignal(t, f.waitCtx, entered)
				if i == 0 && row.change {
					setSchedulingPriority(t, f, []string{"high"})
				}
				release <- struct{}{}
				awaitAttempt(f, j)
				if err := f.e.collect(f.ctx); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func schedulingFixture(t *testing.T) *fixture {
	f := newFixture(t, controlTasks("short"), nil)
	addExecutionGoal(t, f, "long", controlTasks("long", "middle", "end"), []graph.Edge{{From: "long", To: "middle"}, {From: "middle", To: "end"}})
	addExecutionGoal(t, f, "before", controlTasks("prep"), nil)
	addExecutionGoal(t, f, "high", controlTasks("target"), []graph.Edge{{FromGoal: "before", From: "prep", To: "target"}})
	activateExecution(t, f)
	selectExecution(t, f, "project", "start", "")
	f.e.deps.Limits.MaxParallelTasks = 1
	return f
}

func setSchedulingPriority(t *testing.T, f *fixture, goals []string) {
	c, err := f.db.ExecutionControl(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.SetGoalPriority(f.ctx, goals, c.Generation); err != nil {
		t.Fatal(err)
	}
}

func caseTouchesPreventConcurrentStart(t *testing.T) {
	t.Parallel()
	for _, touches := range [][]string{{"SRC/"}, nil} {
		t.Run(strings.Join(touches, ""), func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, []graph.Task{{ID: "t1", Touches: touches}, {ID: "t2", Touches: []string{"src/file.txt"}}}, nil)
			entered := make(chan struct{})
			release := make(chan struct{})
			defer close(release)
			f.provider.set("t1/implementer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
				close(entered)
				select {
				case <-release:
				case <-ctx.Done():
					return codex.Response{}, ctx.Err()
				}
				return writeSubmit("t1.txt", "first\n"), nil
			})
			f.tick()
			awaitSignal(t, f.waitCtx, entered)
			f.tick()
			if f.task("t2").Status == graph.Running || len(f.runs("t2")) != 0 {
				t.Fatal("overlapping or unspecified touches started concurrently")
			}
			release <- struct{}{}
			f.done()
		})
	}
}

func casePriorityAdmission(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"overlapping gate forbids all stops", testPriorityGate},
		{"fix implement wakes priority admission", testPriorityImplementWake},
		{"overlapping implement yields before unrelated work", testPriorityOverlap},
		{"reduced limit yields only for priority", testPriorityReducedLimit},
		{"held priority leaves one slot for single comparison arm", testPriorityCompareSlot},
		{"immediate higher priority starts beside held candidate", testPriorityImmediate},
	} {
		t.Run(row.name, row.check)
	}
}

func testPriorityGate(t *testing.T) {
	t.Parallel()
	f := newFixture(t, controlTasks("t1", "other"), nil)
	gateEntered := stopStage(t, f, "gate")
	otherEntered, _ := holdControlTask(f, "other")
	activateExecution(t, f)
	selectExecution(t, f, "project", "start", "")
	f.tick()
	awaitSignal(t, f.waitCtx, gateEntered)
	awaitSignal(t, f.waitCtx, otherEntered)
	addExecutionGoal(t, f, "high", []graph.Task{{ID: "high", Touches: []string{"t1.txt", "other.txt"}}}, nil)
	selectExecution(t, f, "goal", "start", "high")
	setSchedulingPriority(t, f, []string{"high"})
	f.tick()
	for _, id := range []string{"t1", "other"} {
		j := f.e.active[taskKey{"g1", id}]
		if j == nil || priorityJobStopping(j) {
			t.Fatal("unstartable priority canceled an occupant", id)
		}
	}
	if len(f.e.active) != 2 || f.provider.count("high/implementer") != 0 {
		t.Fatal("priority bypassed overlapping gate")
	}
}

func testPriorityImplementWake(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	addExecutionGoal(t, f, "high", controlTasks("high"), nil)
	f.setGate(gateArgs("fail"))
	gateEntered, finishGate := make(chan struct{}), make(chan struct{})
	f.deps.Gate = waitingGate{entered: gateEntered, finish: finishGate}
	f.deps.Limits.MaxParallelTasks = 1
	f.provider.set("t1/implementer", func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("t1.txt", "first round\n"), nil
		}
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	high, _ := holdControlTask(f, "high")
	activateExecution(t, f)
	selectExecution(t, f, "goal", "start", "g1")
	ticks := make(chan int64, 64)
	f.deps.AfterTick = func() {
		generation := int64(-1)
		if len(f.e.wake) == 0 {
			generation = f.e.ctl.generation
		}
		ticks <- generation
	}
	watchWakeRun(t, f)
	awaitSignal(t, f.waitCtx, gateEntered)
	selectExecution(t, f, "goal", "start", "high")
	setSchedulingPriority(t, f, []string{"high"})
	control, err := f.db.ExecutionControl(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	f.e.Wake()
	// Drain the selection wake while gate is held, so it cannot mask a missing stage-entry event.
	for awaitSignal(t, f.waitCtx, ticks) != control.Generation {
	}
	if f.task("t1").Status != graph.Running || f.provider.count("high/implementer") != 0 {
		t.Fatal("priority interrupted the gate instead of waiting for implement")
	}
	close(finishGate)
	awaitSignal(t, f.waitCtx, high)
	if task := f.task("t1"); task.Status != graph.Paused || task.Attempt != 1 {
		t.Fatal("fix implement did not yield through paused", task)
	}
	gates, implements := runsAt(f.runs("t1"), "gate"), runsAt(f.runs("t1"), "implement")
	if len(gates) != 1 || gates[0].Failure != graph.GateFailed || len(implements) != 2 || implements[1].Round != 2 || implements[1].Status != "interrupted" {
		t.Fatal("priority did not stop the gate-failure fix round", gates, implements)
	}
	state, err := f.db.TaskExecution(f.ctx, ref(f.task("t1")))
	if err != nil || !state.Selected {
		t.Fatal("event-driven pause cleared selection", state, err)
	}
}

func testPriorityOverlap(t *testing.T) {
	t.Parallel()
	f := newFixture(t, controlTasks("overlap", "unrelated"), nil)
	a, _ := holdControlTask(f, "overlap")
	b, _ := holdControlTask(f, "unrelated")
	activateExecution(t, f)
	selectExecution(t, f, "project", "start", "")
	f.tick()
	awaitSignal(t, f.waitCtx, a)
	awaitSignal(t, f.waitCtx, b)
	overlap, unrelated := f.e.active[taskKey{"g1", "overlap"}], f.e.active[taskKey{"g1", "unrelated"}]
	addExecutionGoal(t, f, "high", []graph.Task{{ID: "high", Touches: []string{"overlap.txt"}}}, nil)
	selectExecution(t, f, "goal", "start", "high")
	setSchedulingPriority(t, f, []string{"high"})
	high, _ := holdControlTask(f, "high")
	f.tick()
	if !priorityJobStopping(overlap) || priorityJobStopping(unrelated) {
		t.Fatal("did not select exactly the overlapping occupant")
	}
	awaitAttempt(f, overlap)
	f.tick()
	awaitSignal(t, f.waitCtx, high)
	if f.e.active[taskKey{"g1", "unrelated"}] != unrelated || f.task("overlap").Status != graph.Paused || len(f.e.active) != 2 {
		t.Fatal("priority did not start beside unchanged unrelated work")
	}
}

func testPriorityReducedLimit(t *testing.T) {
	t.Parallel()
	ids := []string{"a", "b", "c", "d"}
	f := newFixture(t, controlTasks(ids...), nil)
	entered := make([]<-chan struct{}, 0, len(ids))
	for _, id := range ids {
		ch, _ := holdControlTask(f, id)
		entered = append(entered, ch)
	}
	activateExecution(t, f)
	selectExecution(t, f, "project", "start", "")
	f.e.deps.Limits.MaxParallelTasks = 4
	f.tick()
	for _, ch := range entered {
		awaitSignal(t, f.waitCtx, ch)
	}
	f.e.deps.Limits.MaxParallelTasks = 2
	f.tick()
	if len(f.e.active) != 4 {
		t.Fatal("lowering limit discarded occupancy")
	}
	for _, j := range f.e.active {
		if priorityJobStopping(j) {
			t.Fatal("lowering limit alone stopped work")
		}
	}
	addExecutionGoal(t, f, "high", controlTasks("high"), nil)
	selectExecution(t, f, "goal", "start", "high")
	setSchedulingPriority(t, f, []string{"high"})
	high, _ := holdControlTask(f, "high")
	f.tick()
	var stopped []*job
	for _, j := range f.e.active {
		if priorityJobStopping(j) {
			stopped = append(stopped, j)
		}
	}
	if len(stopped) != 3 {
		t.Fatal("priority must free three of four slots for the new limit", len(stopped))
	}
	for _, j := range stopped {
		awaitAttempt(f, j)
	}
	f.tick()
	awaitSignal(t, f.waitCtx, high)
	if len(f.e.active) != 2 {
		t.Fatal("priority start did not respect reduced limit", len(f.e.active))
	}
}

func testPriorityCompareSlot(t *testing.T) {
	t.Parallel()
	f := newCompareFixture(t, "a", "b")
	arm := f.task("a")
	arm.ID = "c"
	addExecutionGoal(t, f, "theora-compare-y", []graph.Task{arm}, nil)
	addExecutionGoal(t, f, "low", controlTasks("l", "n"), nil)
	activateExecution(t, f)
	selectExecution(t, f, "project", "start", "")
	low, canceled := holdPriorityStop(t, f, "l")
	n, _ := holdControlTask(f, "n")
	f.e.deps.Limits.MaxParallelTasks = 3
	f.tick()
	awaitSignal(t, f.waitCtx, low)
	awaitSignal(t, f.waitCtx, n)
	addExecutionGoal(t, f, "high", []graph.Task{{ID: "high", Touches: []string{"l.txt"}}}, nil)
	selectExecution(t, f, "goal", "start", "high")
	setSchedulingPriority(t, f, []string{"high"})
	setCompareStopped(t, f, true)
	setCompareStopped(t, f, false)
	for _, stopped := range []bool{true, false} {
		if _, err := f.db.SetGoalStopped(f.ctx, "theora-compare-y", stopped); err != nil {
			t.Fatal(err)
		}
	}
	c := make(chan struct{})
	f.provider.set("c/arm-a", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		close(c)
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	f.tick()
	awaitSignal(t, f.waitCtx, canceled)
	awaitSignal(t, f.waitCtx, c)
	if f.e.active[taskKey{f.goalID, "a"}] != nil || f.e.active[taskKey{f.goalID, "b"}] != nil || f.e.active[taskKey{"high", "high"}] != nil || len(f.e.active) != 3 {
		t.Fatal("held priority split comparison pair or consumed single arm slot")
	}
}

func testPriorityImmediate(t *testing.T) {
	t.Parallel()
	f := newFixture(t, controlTasks("l"), nil)
	activateExecution(t, f)
	selectExecution(t, f, "project", "start", "")
	low, canceled := holdPriorityStop(t, f, "l")
	f.tick()
	awaitSignal(t, f.waitCtx, low)
	addExecutionGoal(t, f, "h1", controlTasks("h1"), nil)
	addExecutionGoal(t, f, "h2", []graph.Task{{ID: "h2", Touches: []string{"l.txt"}}}, nil)
	selectExecution(t, f, "project", "start", "")
	setSchedulingPriority(t, f, []string{"h1", "h2"})
	high, _ := holdControlTask(f, "h1")
	f.tick()
	awaitSignal(t, f.waitCtx, canceled)
	awaitSignal(t, f.waitCtx, high)
	if f.e.active[taskKey{"h2", "h2"}] != nil || len(f.e.active) != 2 {
		t.Fatal("held second priority blocked immediate higher priority or bypassed occupancy")
	}
}

func priorityJobStopping(j *job) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.userStop
}

func holdPriorityStop(t *testing.T, f *fixture, id string) (<-chan struct{}, <-chan struct{}) {
	entered, canceled, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	t.Cleanup(func() { close(release) })
	f.provider.set(id+"/implementer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		close(entered)
		<-ctx.Done()
		close(canceled)
		awaitSignal(t, f.waitCtx, release)
		return codex.Response{}, ctx.Err()
	})
	return entered, canceled
}
