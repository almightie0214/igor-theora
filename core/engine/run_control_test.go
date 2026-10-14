package engine

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestRunControlPlan(t *testing.T) {
	t.Parallel()
	tasks := []graph.Task{
		{GoalID: "g", ID: "a", Seq: 1, Status: graph.ReadyStatus},
		{GoalID: "g", ID: "b", Seq: 2, Status: graph.Running},
		{GoalID: "other", ID: "c", Seq: 3, Status: graph.ReadyStatus},
		{GoalID: "other", ID: "d", Seq: 4, Status: graph.ReadyStatus},
	}
	edges := []graph.Edge{{GoalID: "g", FromGoal: "other", From: "d", To: "b"}}
	for _, mode := range []string{store.ControlStopped, store.ControlRunning, store.ControlUntil, store.ControlDraining} {
		t.Run(mode, func(t *testing.T) {
			c := store.RunControl{Mode: mode}
			if mode == store.ControlUntil {
				c.Target = "g/b"
			}
			p, next := controlPlan(c, tasks, edges, controlBusy{active: 1}, nil)
			if next != "" {
				t.Fatal("unexpected transition", next)
			}
			wantScope := map[taskKey]bool{}
			for _, r := range graph.UpTo(tasks, edges, 2) {
				wantScope[taskKey{r.GoalID, r.ID}] = true
			}
			if mode == store.ControlUntil && !reflect.DeepEqual(p.scope, wantScope) {
				t.Fatalf("range differs from UpTo: %v != %v", p.scope, wantScope)
			}
			for _, task := range tasks {
				for _, continued := range []bool{false, true} {
					want := mode == store.ControlRunning || (mode == store.ControlUntil && wantScope[taskKey{task.GoalID, task.ID}]) || (mode == store.ControlDraining && continued)
					if p.allows(ref(task), continued) != want {
						t.Errorf("%s continued=%v permission", task.ID, continued)
					}
				}
			}
			if p.ancillary() != (mode == store.ControlRunning || mode == store.ControlUntil) {
				t.Error("ancillary permission")
			}
		})
	}
	p, _ := controlPlan(store.RunControl{Mode: store.ControlUntil, Target: "g"}, tasks, edges, controlBusy{}, nil)
	if !p.allows(ref(tasks[3]), false) || p.allows(ref(tasks[2]), false) {
		t.Fatal("Goal boundary or cross-Goal prerequisite lost")
	}
	checkControlTransitions(t, tasks)
}

func checkControlTransitions(t *testing.T, tasks []graph.Task) {
	ended := append([]graph.Task(nil), tasks...)
	ended[0].Status = graph.Done
	ended[1].Status, ended[1].BlockedReason = graph.Blocked, "closed: finished"
	for _, target := range []string{"g/b", "gone/task"} {
		for _, busy := range []controlBusy{{}, {active: 1}, {continued: 1}, {reads: true}} {
			p, next := controlPlan(store.RunControl{Mode: store.ControlUntil, Target: target}, ended, nil, busy, nil)
			want := store.ControlDraining
			reason := "until reached"
			if target == "gone/task" {
				reason = "until target missing"
			}
			if busy == (controlBusy{}) {
				want, reason = store.ControlStopped, "drained"
			}
			if next != want || p.mode != want || p.reason != reason {
				t.Fatalf("until transition: %+v %s", p, next)
			}
			p, next = controlPlan(store.RunControl{Mode: store.ControlDraining}, ended, nil, busy, nil)
			if busy != (controlBusy{}) && (next != "" || !p.allows(ref(tasks[3]), true)) {
				t.Fatal("draining must retain all continuation work", p, next)
			}
			if busy == (controlBusy{}) && next != store.ControlStopped {
				t.Fatal("idle drain did not stop")
			}
		}
	}
}

func controlTasks(ids ...string) []graph.Task {
	var tasks []graph.Task
	for _, id := range ids {
		tasks = append(tasks, graph.Task{ID: id, Touches: []string{id + ".txt"}})
	}
	return tasks
}

func setControl(t *testing.T, f *fixture, mode, target string) {
	changed, err := f.db.SetRunControl(f.ctx, store.RunControl{Mode: mode, Target: target}, nil)
	if err != nil || !changed {
		t.Fatal("set control", changed, err)
	}
}

func wantControl(t *testing.T, f *fixture, mode, target string) {
	c, err := f.db.RunControl(f.ctx)
	if err != nil || c != (store.RunControl{Mode: mode, Target: target}) {
		t.Fatalf("control = %+v, error %v; want %s %s", c, err, mode, target)
	}
}

// Each actual provider request stays open until released or engine interruption.
func holdControlTask(f *fixture, id string) (<-chan struct{}, chan<- struct{}) {
	entered, release := make(chan struct{}, 4), make(chan struct{})
	f.provider.set(id+"/implementer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		entered <- struct{}{}
		select {
		case <-release:
			return writeSubmit(id+".txt", "controlled\n"), nil
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	})
	return entered, release
}

func finishControlTask(t *testing.T, f *fixture, id string, release chan<- struct{}) {
	j := f.e.active[taskKey{"g1", id}]
	if j == nil {
		t.Fatal("task not active", id)
	}
	release <- struct{}{}
	awaitAttempt(t, j)
	f.tick()
	if f.task(id).Status != graph.Done {
		t.Fatal("task did not complete", f.task(id), f.log.String())
	}
}

// Record publication at the engine's Git boundary, independent of fixture refs.
type controlDesignGit struct {
	Git
	mu              sync.Mutex
	commits, pushes int
}

func (g *controlDesignGit) CommitGoalDesign(ctx context.Context, tree, goal, body string) (string, error) {
	g.mu.Lock()
	g.commits++
	g.mu.Unlock()
	return g.Git.CommitGoalDesign(ctx, tree, goal, body)
}

func (g *controlDesignGit) PushCommit(ctx context.Context, remote, commit, branch string) error {
	g.mu.Lock()
	g.pushes++
	g.mu.Unlock()
	return g.Git.PushCommit(ctx, remote, commit, branch)
}

func (g *controlDesignGit) counts() (int, int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.commits, g.pushes
}

func TestRunControlAdmission(t *testing.T) {
	t.Parallel()
	f := newFixture(t, controlTasks("t1", "t2", "t3"), nil)
	publication := &controlDesignGit{Git: f.deps.Git}
	f.deps.Git = publication
	f.deps.Limits.MaxParallelTasks = 3
	f.e = New(f.deps)
	updateDesign(t, f, "Control design\n")
	setControl(t, f, store.ControlStopped, "")
	f.tick()
	for _, id := range []string{"t1", "t2", "t3"} {
		if len(f.runs(id)) != 0 {
			t.Fatal("stopped started a run", id)
		}
	}
	commits, pushes := publication.counts()
	if commits != 0 || pushes != 0 || f.provider.requestCount() != 0 {
		t.Fatalf("stopped publication calls: commits=%d pushes=%d; provider requests=%d", commits, pushes, f.provider.requestCount())
	}
	a, releaseA := holdControlTask(f, "t1")
	b, releaseB := holdControlTask(f, "t2")
	c, releaseC := holdControlTask(f, "t3")
	setControl(t, f, store.ControlUntil, "g1/t2")
	f.tick()
	awaitSignal(t, a)
	awaitSignal(t, b)
	commits, pushes = publication.counts()
	if commits != 1 || pushes != 1 {
		t.Fatalf("until design publication calls: commits=%d pushes=%d", commits, pushes)
	}
	if len(f.runs("t3")) != 0 || f.task("t3").Status == graph.Running {
		t.Fatal("until B admitted C")
	}
	setControl(t, f, store.ControlRunning, "")
	f.tick()
	awaitSignal(t, c)
	finishControlTask(t, f, "t1", releaseA)
	finishControlTask(t, f, "t2", releaseB)
	finishControlTask(t, f, "t3", releaseC)
	wantControl(t, f, store.ControlRunning, "")
}

func TestRunControlDrain(t *testing.T) {
	t.Parallel()
	for _, restartRunning := range []bool{false, true} {
		t.Run(map[bool]string{false: "drained", true: "cancel drain"}[restartRunning], func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, controlTasks("t1", "t2"), nil)
			a, releaseA := holdControlTask(f, "t1")
			b, releaseB := holdControlTask(f, "t2")
			setControl(t, f, store.ControlUntil, "g1/t1")
			f.tick()
			awaitSignal(t, a)
			setControl(t, f, store.ControlDraining, "")
			f.tick()
			wantControl(t, f, store.ControlDraining, "")
			if len(f.runs("t2")) != 0 {
				t.Fatal("draining started B")
			}
			if restartRunning {
				setControl(t, f, store.ControlRunning, "")
				f.tick()
				awaitSignal(t, b)
				wantControl(t, f, store.ControlRunning, "")
			}
			finishControlTask(t, f, "t1", releaseA)
			if restartRunning {
				finishControlTask(t, f, "t2", releaseB)
				wantControl(t, f, store.ControlRunning, "")
			} else {
				wantControl(t, f, store.ControlStopped, "")
				if len(f.runs("t2")) != 0 {
					t.Fatal("drain completion started B")
				}
				requireText(t, f.log.String(), `"level":"INFO","msg":"run control","mode":"stopped","reason":"drained"`)
			}
		})
	}
	t.Run("target compare-and-set", testControlTargetChange)
}

func testControlTargetChange(t *testing.T) {
	t.Parallel()
	f := newFixture(t, controlTasks("t1", "t2"), nil)
	a, releaseA := holdControlTask(f, "t1")
	b, releaseB := holdControlTask(f, "t2")
	setControl(t, f, store.ControlUntil, "g1/t1")
	f.tick()
	awaitSignal(t, a)
	j := f.e.active[taskKey{"g1", "t1"}]
	releaseA <- struct{}{}
	awaitAttempt(t, j)
	f.e.afterControlRead = func() {
		setControl(t, f, store.ControlUntil, "g1/t2")
	}
	f.tick()
	f.e.afterControlRead = nil
	wantControl(t, f, store.ControlUntil, "g1/t2")
	if f.e.ctl.mode != store.ControlStopped || strings.Contains(f.log.String(), `"msg":"run control"`) || len(f.runs("t2")) != 0 {
		t.Fatal("CAS overwrote target or changed this tick's rules", f.log.String())
	}
	f.tick()
	awaitSignal(t, b)
	finishControlTask(t, f, "t2", releaseB)
	wantControl(t, f, store.ControlStopped, "")
}

func replaceControlEngine(t *testing.T, f *fixture) {
	f.cancel()
	if err := f.e.stop(context.Background()); err != nil {
		t.Fatal("stop interrupted engine", err)
	}
	f.ctx, f.cancel = context.WithCancel(context.Background())
	t.Cleanup(f.cancel)
	f.e = New(f.deps)
}

func checkControlContinuation(t *testing.T, f *fixture, id string, first store.Run) {
	runs := runsAt(f.runs(id), "implement")
	if len(runs) != 2 || runs[0].Status != "interrupted" || runs[1].Attempt != first.Attempt || runs[1].Worktree != first.Worktree || len(runsAt(f.runs(id), "prepare")) != 1 {
		t.Fatal("not the same attempt and worktree", runs)
	}
	var result attemptRunResult
	if err := json.Unmarshal([]byte(runs[1].Result), &result); err != nil || result.ContinuedFrom != first.ID {
		t.Fatal("continuation provenance missing", runs[1].Result, err)
	}
}

func TestRunControlDrainAfterRestart(t *testing.T) {
	t.Parallel()
	tasks := controlTasks("t1", "t2", "t3")
	tasks[1].Touches = tasks[0].Touches
	f := newFixture(t, tasks, nil)
	f.deps.Limits.MaxParallelTasks = 3
	f.e = New(f.deps)
	a, releaseA := holdControlTask(f, "t1")
	c, releaseC := holdControlTask(f, "t3")
	f.tick()
	awaitSignal(t, a)
	awaitSignal(t, c)
	firstA, firstC := runsAt(f.runs("t1"), "implement")[0], runsAt(f.runs("t3"), "implement")[0]
	setControl(t, f, store.ControlUntil, "g1/t2")
	f.tick()
	setControl(t, f, store.ControlDraining, "")
	f.tick()
	replaceControlEngine(t, f)
	f.tick()
	wantControl(t, f, store.ControlDraining, "")
	awaitSignal(t, a)
	awaitSignal(t, c)
	if len(f.runs("t2")) != 0 || len(f.e.active) != 2 {
		t.Fatal("drain restart admitted B or dropped outside C")
	}
	finishControlTask(t, f, "t1", releaseA)
	wantControl(t, f, store.ControlDraining, "")
	finishControlTask(t, f, "t3", releaseC)
	wantControl(t, f, store.ControlStopped, "")
	checkControlContinuation(t, f, "t1", firstA)
	checkControlContinuation(t, f, "t3", firstC)
	if len(f.runs("t2")) != 0 {
		t.Fatal("drain admitted B")
	}
}

func TestRunControlAncillary(t *testing.T) {
	t.Parallel()
	t.Run("curator", func(t *testing.T) {
		t.Parallel()
		f := newCurator(t)
		seedCurator(f, curatorMinPairs)
		for _, mode := range []string{store.ControlStopped, store.ControlDraining} {
			setControl(t, f, mode, "")
			checkCurator(t, f) // Publish a merge notice in each control mode.
			if len(runsAt(f.runs("t1"), "curate")) != 0 {
				t.Fatal("curator started while stopped or draining")
			}
		}
		setControl(t, f, store.ControlRunning, "")
		checkCurator(t, f)
		waitCurator(t, f)
		if len(runsAt(f.runs("t1"), "curate")) != 1 {
			t.Fatal("eligible curator never started")
		}
	})
	t.Run("maestro", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, oneTask(), nil)
		f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
			return response(toolCall("ask_user", map[string]any{"question": "Which format?"})), nil
		})
		f.tick()
		f.waitJobs()
		for _, mode := range []string{store.ControlStopped, store.ControlDraining} {
			setControl(t, f, mode, "")
			f.tick()
			if f.task("t1").Status != graph.Blocked || len(runsAt(f.runs("t1"), "maestro")) != 0 {
				t.Fatal("blocked Task started Maestro while stopped or draining")
			}
		}
		setControl(t, f, store.ControlUntil, "g1/t1")
		f.tick()
		f.waitJobs()
		if len(runsAt(f.runs("t1"), "maestro")) != 1 {
			t.Fatal("until did not admit Maestro")
		}
	})
	t.Run("Goal review", testControlGoalReview)
	t.Run("brief", testControlBrief)
}

func testControlGoalReview(t *testing.T) {
	t.Parallel()
	f := newFixture(t, twoReviewTasks(), nil)
	for _, id := range []string{"t1", "t2"} {
		f.transition(id, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
		f.transition(id, graph.Event{Kind: graph.AttemptStarted})
		seedTaskMerge(f, id)
		f.transition(id, graph.Event{Kind: graph.AttemptMerged, Commit: f.base})
	}
	for _, mode := range []string{store.ControlStopped, store.ControlDraining} {
		setControl(t, f, mode, "")
		f.tick()
		if len(f.runs("goal-review")) != 0 || f.task("goal-review").Status != graph.ReadyStatus {
			t.Fatal("Goal review started while stopped or draining, or ready transition was blocked")
		}
	}
	setControl(t, f, store.ControlUntil, "g1")
	f.tick()
	f.waitJobs()
	if len(runsAt(f.runs("goal-review"), "goal_review")) != 1 {
		t.Fatal("in-range Goal review did not start")
	}
	setControl(t, f, store.ControlStopped, "")
	f.tick()
	if f.task("goal-review").Status != graph.Done {
		t.Fatal("stopped blocked applying Goal review result", f.log.String())
	}
}

func testControlBrief(t *testing.T) {
	t.Parallel()
	f := newBriefFixture(t, oneTask())
	queueBrief(t, f)
	entered := make(chan struct{}, 1)
	f.provider.set("/briefer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		entered <- struct{}{}
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	setControl(t, f, store.ControlStopped, "")
	f.tick()
	awaitSignal(t, entered)
	// A live brief is deliberately not busy work for automatic draining.
	setControl(t, f, store.ControlDraining, "")
	f.tick()
	wantControl(t, f, store.ControlStopped, "")
	if f.e.brief == nil || len(f.runs("t1")) != 0 {
		t.Fatal("brief lost or Task started while stopped")
	}
}

func TestRunControlContinuedAdmission(t *testing.T) {
	t.Parallel()
	for _, limit := range []int{1, 2} {
		t.Run(map[int]string{1: "slots", 2: "touches"}[limit], func(t *testing.T) {
			t.Parallel()
			tasks := controlTasks("t1", "t2")
			tasks[0].Touches, tasks[1].Touches = []string{"shared/"}, []string{"shared/"}
			f := newFixture(t, tasks, nil)
			f.deps.Limits.SharedPaths = []string{"shared/"}
			f.e = New(f.deps)
			a, releaseA := holdControlTask(f, "t1")
			b, releaseB := holdControlTask(f, "t2")
			f.tick()
			awaitSignal(t, a)
			awaitSignal(t, b)
			firstA, firstB := runsAt(f.runs("t1"), "implement")[0], runsAt(f.runs("t2"), "implement")[0]
			setControl(t, f, store.ControlStopped, "")
			f.deps.Limits.MaxParallelTasks = limit
			f.deps.Limits.SharedPaths = nil
			replaceControlEngine(t, f)
			f.tick()
			setControl(t, f, store.ControlRunning, "")
			f.tick()
			awaitSignal(t, a)
			if len(f.e.active) != 1 || len(runsAt(f.runs("t2"), "implement")) != 1 {
				t.Fatal("continuation ignored slots or touches")
			}
			finishControlTask(t, f, "t1", releaseA)
			awaitSignal(t, b)
			finishControlTask(t, f, "t2", releaseB)
			checkControlContinuation(t, f, "t1", firstA)
			checkControlContinuation(t, f, "t2", firstB)
		})
	}
}

func TestRunControlSuspendedFreesSlot(t *testing.T) {
	t.Parallel()
	for _, clearLine := range []bool{false, true} {
		t.Run(map[bool]string{false: "until drains", true: "line cleared"}[clearLine], func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, controlTasks("t2", "t1"), nil)
			// t2 must have the earlier seq for the range, but t1 must start first.
			f.transition("t2", graph.Event{Kind: graph.Close, Reason: "wait for suspended t1"})
			f.deps.Limits.MaxParallelTasks = 1
			f.e = New(f.deps)
			a, releaseA := holdControlTask(f, "t1")
			b, releaseB := holdControlTask(f, "t2")
			f.tick()
			awaitSignal(t, a)
			first := runsAt(f.runs("t1"), "implement")[0]
			setControl(t, f, store.ControlStopped, "")
			replaceControlEngine(t, f)
			f.transition("t2", graph.Event{Kind: graph.Retry, AllDependenciesDone: true})
			count := f.provider.requestCount()
			f.tick()
			if f.provider.requestCount() != count || len(f.e.active) != 0 || f.task("t1").Status != graph.Running {
				t.Fatal("stopped continued A")
			}
			setControl(t, f, store.ControlUntil, "g1/t2")
			f.tick()
			awaitSignal(t, b)
			if len(f.e.active) != 1 || f.e.continued[taskKey{"g1", "t1"}] == nil || f.task("t1").Status != graph.Running {
				t.Fatal("suspended A occupied slot or started outside range")
			}
			if clearLine {
				setControl(t, f, store.ControlRunning, "")
				f.tick()
				if len(runsAt(f.runs("t1"), "implement")) != 1 {
					t.Fatal("continuation exceeded max_parallel_tasks")
				}
			}
			finishControlTask(t, f, "t2", releaseB)
			awaitSignal(t, a)
			mode := store.ControlDraining
			if clearLine {
				mode = store.ControlRunning
			}
			wantControl(t, f, mode, "")
			if len(f.e.active) != 1 || f.e.active[taskKey{"g1", "t1"}] == nil {
				t.Fatal("A did not continue in B's completion tick")
			}
			finishControlTask(t, f, "t1", releaseA)
			checkControlContinuation(t, f, "t1", first)
			if !clearLine {
				mode = store.ControlStopped
			}
			wantControl(t, f, mode, "")
		})
	}
}
