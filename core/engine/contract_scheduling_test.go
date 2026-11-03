package engine

import (
	"context"
	"github.com/almightie0214/igor-theora/core/codex"

	"github.com/almightie0214/igor-theora/core/graph"
	"os"

	"strings"
	"testing"
	"testing/synctest"
)

func caseHappyPathSingleTask(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubbleCaseHappyPathSingleTask)
}

func bubbleCaseHappyPathSingleTask(t *testing.T) {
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
	t.Run("dependent base", caseDependentBaseLeaf)
}

func caseDependentBaseLeaf(t *testing.T) { synctest.Test(t, bubbleCaseDependentBaseLeaf) }

func bubbleCaseDependentBaseLeaf(t *testing.T) {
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
		bubble := func(t *testing.T) {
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
		}
		t.Run(row.name, func(t *testing.T) { t.Parallel(); synctest.Test(t, bubble) })
	}
}

func schedulingFixture(t *testing.T) *fixture {
	f := newFixture(t, controlTasks("short"), nil)
	addExecutionGoal(t, f, "long", controlTasks("long", "middle", "end"), []graph.Edge{{From: "long", To: "middle"}, {From: "middle", To: "end"}})
	addExecutionGoal(t, f, "before", controlTasks("prep"), nil)
	addExecutionGoal(t, f, "high", controlTasks("target"), []graph.Edge{{FromGoal: "before", From: "prep", To: "target"}})
	clearSelection(t, f)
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
		bubble := func(t *testing.T) {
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
		}
		t.Run(strings.Join(touches, ""), func(t *testing.T) { t.Parallel(); synctest.Test(t, bubble) })
	}
}

func caseVacantAdmission(t *testing.T) {
	t.Parallel()
	t.Run("priority waits for natural completion", testVacantPriority)
	t.Run("overlap does not reserve vacant slot", testVacantTouches)
	t.Run("reduced limit converges", testVacantReduced)
	t.Run("fix implement continues", testVacantFix)
}

func holdVacant(f *fixture, id string) (<-chan context.Context, chan<- struct{}) {
	entered, release := make(chan context.Context, 1), make(chan struct{}, 1)
	f.provider.set(id+"/implementer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		entered <- ctx
		select {
		case <-release:
			return writeSubmit(id+".txt", "fixed\n"), nil
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	})
	return entered, release
}

func checkVacantWorker(t *testing.T, f *fixture, goal, id string, ctx context.Context) {
	r := graph.TaskRef{GoalID: goal, ID: id}
	task, err := f.db.Task(f.ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	runs, err := f.db.Runs(f.ctx, r, nil)
	if err != nil {
		t.Fatal(err)
	}
	impl := runsAt(runs, "implement")
	state, err := f.db.TaskExecution(f.ctx, r)
	if err != nil || !state.Selected || ctx.Err() != nil || task.Status != graph.Running || task.Attempt != 1 || len(impl) == 0 || impl[len(impl)-1].Status != "running" || impl[len(impl)-1].Attempt != 1 {
		t.Fatalf("worker changed: task=%+v impl=%+v selection=%+v ctx=%v err=%v", task, impl, state, ctx.Err(), err)
	}
}

func testVacantPriority(t *testing.T) { t.Parallel(); synctest.Test(t, bubbleTestVacantPriority) }

func bubbleTestVacantPriority(t *testing.T) {
	f := newFixture(t, controlTasks("low"), nil)
	addExecutionGoal(t, f, "other", controlTasks("other"), nil)
	addExecutionGoal(t, f, "high", controlTasks("high"), nil)
	clearSelection(t, f)
	selectExecution(t, f, "goal", "start", "g1")
	f.e.deps.Limits.MaxParallelTasks = 1
	low, release := holdVacant(f, "low")
	high, _ := holdVacant(f, "high")
	f.tick()
	ctx := awaitSignal(t, f.waitCtx, low)
	j := f.e.active[taskKey{"g1", "low"}]
	before, err := f.db.TaskExecution(f.ctx, graph.TaskRef{GoalID: "g1", ID: "low"})
	if err != nil {
		t.Fatal(err)
	}
	selectExecution(t, f, "goal", "start", "other")
	selectExecution(t, f, "goal", "start", "high")
	setSchedulingPriority(t, f, []string{"high"})
	f.tick()
	checkVacantWorker(t, f, "g1", "low", ctx)
	after, err := f.db.TaskExecution(f.ctx, graph.TaskRef{GoalID: "g1", ID: "low"})
	if err != nil || after != before || len(f.e.active) != 1 || f.provider.count("high/implementer") != 0 {
		t.Fatal("selection or occupancy changed", before, after, err)
	}
	release <- struct{}{}
	awaitAttempt(f, j)
	f.tick()
	awaitSignal(t, f.waitCtx, high)
	if f.task("low").Status != graph.Done || f.e.active[taskKey{"other", "other"}] != nil || len(f.e.active) != 1 {
		t.Fatal("wrong next occupant", f.task("low"), f.e.active)
	}
}

func testVacantTouches(t *testing.T) { t.Parallel(); synctest.Test(t, bubbleTestVacantTouches) }

func bubbleTestVacantTouches(t *testing.T) {
	f := newFixture(t, controlTasks("low"), nil)
	clearSelection(t, f)
	selectExecution(t, f, "goal", "start", "g1")
	low, _ := holdVacant(f, "low")
	f.tick()
	ctx := awaitSignal(t, f.waitCtx, low)
	addExecutionGoal(t, f, "high", []graph.Task{{ID: "high", Touches: []string{"low.txt"}}}, nil)
	addExecutionGoal(t, f, "free", controlTasks("free"), nil)
	selectExecution(t, f, "project", "start", "")
	setSchedulingPriority(t, f, []string{"high", "free"})
	free, _ := holdVacant(f, "free")
	f.tick()
	freeCtx := awaitSignal(t, f.waitCtx, free)
	checkVacantWorker(t, f, "g1", "low", ctx)
	checkVacantWorker(t, f, "free", "free", freeCtx)
	if len(f.e.active) != 2 || f.e.active[taskKey{"high", "high"}] != nil || reviewTask(f, "high", "high").Attempt != 0 {
		t.Fatal("blocked candidate reserved slot", f.e.active)
	}
}

func testVacantReduced(t *testing.T) { t.Parallel(); synctest.Test(t, bubbleTestVacantReduced) }

func bubbleTestVacantReduced(t *testing.T) {
	ids := []string{"a", "b", "c", "d"}
	f := newFixture(t, controlTasks(ids...), nil)
	clearSelection(t, f)
	selectExecution(t, f, "goal", "start", "g1")
	f.e.deps.Limits.MaxParallelTasks = 4
	contexts := make([]<-chan context.Context, 4)
	releases := make([]chan<- struct{}, 4)
	for i, id := range ids {
		contexts[i], releases[i] = holdVacant(f, id)
	}
	f.tick()
	live := make([]context.Context, 4)
	for i := range ids {
		live[i] = awaitSignal(t, f.waitCtx, contexts[i])
	}
	f.e.deps.Limits.MaxParallelTasks = 2
	addExecutionGoal(t, f, "high", controlTasks("high"), nil)
	selectExecution(t, f, "goal", "start", "high")
	setSchedulingPriority(t, f, []string{"high"})
	high, _ := holdVacant(f, "high")
	for n := 0; n < 3; n++ {
		f.tick()
		if len(f.e.active) != 4-n || f.provider.count("high/implementer") != 0 {
			t.Fatal("started over limit", n, f.e.active)
		}
		for i := n; i < 4; i++ {
			checkVacantWorker(t, f, "g1", ids[i], live[i])
		}
		j := f.e.active[taskKey{"g1", ids[n]}]
		releases[n] <- struct{}{}
		awaitAttempt(f, j)
	}
	f.tick()
	awaitSignal(t, f.waitCtx, high)
	checkVacantWorker(t, f, "g1", "d", live[3])
	if len(f.e.active) != 2 {
		t.Fatal("wrong occupancy after convergence", f.e.active)
	}
}

func testVacantFix(t *testing.T) { t.Parallel(); synctest.Test(t, bubbleTestVacantFix) }

func bubbleTestVacantFix(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	f.setGate(gateArgs("content", "t1.txt", "fixed\n"))
	f.e.deps.Limits.MaxParallelTasks = 1
	entered, release := make(chan context.Context, 1), make(chan struct{}, 1)
	f.provider.set("t1/implementer", func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("t1.txt", "first\n"), nil
		}
		entered <- ctx
		select {
		case <-release:
			return writeSubmit("t1.txt", "fixed\n"), nil
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	})
	clearSelection(t, f)
	selectExecution(t, f, "goal", "start", "g1")
	f.tick()
	ctx := awaitSignal(t, f.waitCtx, entered)
	j := f.e.active[taskKey{"g1", "t1"}]
	addExecutionGoal(t, f, "high", controlTasks("high"), nil)
	selectExecution(t, f, "goal", "start", "high")
	setSchedulingPriority(t, f, []string{"high"})
	high, _ := holdVacant(f, "high")
	f.tick()
	checkVacantWorker(t, f, "g1", "t1", ctx)
	impl, gates := runsAt(f.runs("t1"), "implement"), runsAt(f.runs("t1"), "gate")
	if len(impl) != 2 || impl[1].Round != 2 || len(gates) != 1 || gates[0].Failure != graph.GateFailed || len(f.e.active) != 1 {
		t.Fatal("fix state", impl, gates)
	}
	release <- struct{}{}
	awaitAttempt(f, j)
	f.tick()
	awaitSignal(t, f.waitCtx, high)
	if f.task("t1").Status != graph.Done || f.task("t1").Attempt != 1 {
		t.Fatal("fix did not complete same attempt", f.task("t1"))
	}
}
