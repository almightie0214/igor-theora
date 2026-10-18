package engine

import (
	"context"
	"encoding/json"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"sync"
	"testing"
)

func controlTasks(ids ...string) []graph.Task {
	var tasks []graph.Task
	for _, id := range ids {
		tasks = append(tasks, graph.Task{ID: id, Touches: []string{id + ".txt"}})
	}
	return tasks
}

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

func caseRunControlAdmission(t *testing.T) {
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
	awaitSignal(t, f.waitCtx, a)
	awaitSignal(t, f.waitCtx, b)
	commits, pushes = publication.counts()
	if commits != 1 || pushes != 1 {
		t.Fatalf("until design publication calls: commits=%d pushes=%d", commits, pushes)
	}
	if len(f.runs("t3")) != 0 || f.task("t3").Status == graph.Running {
		t.Fatal("until B admitted C")
	}
	setControl(t, f, store.ControlRunning, "")
	f.tick()
	awaitSignal(t, f.waitCtx, c)
	finishControlTask(t, f, "t1", releaseA)
	finishControlTask(t, f, "t2", releaseB)
	finishControlTask(t, f, "t3", releaseC)
	wantControl(t, f, store.ControlRunning, "")
}

func caseRunControlDrainAfterRestart(t *testing.T) {
	t.Parallel()
	tasks := controlTasks("t1", "t2", "t3")
	tasks[1].Touches = tasks[0].Touches
	f := newFixture(t, tasks, nil)
	f.deps.Limits.MaxParallelTasks = 3
	f.e = New(f.deps)
	a, releaseA := holdControlTask(f, "t1")
	c, releaseC := holdControlTask(f, "t3")
	f.tick()
	awaitSignal(t, f.waitCtx, a)
	awaitSignal(t, f.waitCtx, c)
	firstA, firstC := runsAt(f.runs("t1"), "implement")[0], runsAt(f.runs("t3"), "implement")[0]
	setControl(t, f, store.ControlUntil, "g1/t2")
	f.tick()
	setControl(t, f, store.ControlDraining, "")
	f.tick()
	replaceControlEngine(t, f)
	f.tick()
	wantControl(t, f, store.ControlDraining, "")
	awaitSignal(t, f.waitCtx, a)
	awaitSignal(t, f.waitCtx, c)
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

func finishControlTask(t *testing.T, f *fixture, id string, release chan<- struct{}) {
	j := f.e.active[taskKey{"g1", id}]
	if j == nil {
		t.Fatal("task not active", id)
	}
	release <- struct{}{}
	awaitAttempt(f, j)
	f.tick()
	if f.task(id).Status != graph.Done {
		t.Fatal("task did not complete", f.task(id), f.log.String())
	}
}

type controlDesignGit struct {
	Git
	mu              sync.Mutex
	commits, pushes int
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
