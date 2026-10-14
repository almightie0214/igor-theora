package engine

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
)

// A worker paused at a real StartRun/FinishRun boundary, without a goroutine
// that could race the tick under test.
func stagedBuild(f *fixture, stage string, round int, continued int64) *attemptState {
	f.e.reset = true
	f.transition("t1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	a := f.e.newAttempt(f.task("t1"), nil)
	a.round, a.continuedFrom = round, continued
	j := &job{task: a.task, done: make(chan outcome, 1), cancel: func() {}}
	a.job = j
	f.e.active[taskKey{"g1", "t1"}] = j
	f.t.Cleanup(func() { delete(f.e.active, taskKey{"g1", "t1"}) })
	if err := f.e.openStage(f.ctx, a, stage); err != nil {
		f.t.Fatal(err)
	}
	f.e.switching = &buildReady{binary: "ready", head: f.base, since: f.clock.Now()}
	return a
}

func TestRebuildPendingWaitsBetweenStages(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, stage string
		round       int
		continued   int64
		closed      bool
	}{
		{"gate closed", "gate", 1, 0, true},
		{"implement closed", "implement", 1, 0, true},
		{"prepare closed", "prepare", 1, 0, true},
		{"review closed", "review", 1, 0, true},
		{"round two before request", "implement", 2, 0, false},
		{"continued round one before request", "implement", 1, 12, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			a := stagedBuild(f, c.stage, c.round, c.continued)
			if c.closed {
				id := a.runID
				if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
					t.Fatal(err)
				}
				if a.job.last.id != id || a.job.last.open {
					t.Fatal("last run not retained")
				}
			}
			f.tick()
			if !c.closed {
				if err := f.db.AppendEvent(f.ctx, a.runID, "model_request", `{}`, f.clock.Now()); err != nil {
					t.Fatal(err)
				}
				var next *ErrRestartInto
				if err := f.e.Tick(f.ctx); !errors.As(err, &next) {
					t.Fatal("request did not allow switch", err)
				}
			}
		})
	}
}

func TestRebuildPendingHoldsAdmission(t *testing.T) {
	t.Parallel()
	f := newFixture(t, []graph.Task{
		{ID: "t1", Touches: []string{"t1.txt"}}, {ID: "t2", Touches: []string{"t2.txt"}},
		{ID: "t3", Touches: []string{"t3.txt"}}, {ID: "t4", Touches: []string{"t4.txt"}},
	}, nil)
	stagedBuild(f, "gate", 1, 0)
	f.e.deps.Limits.MaxParallelTasks = 4
	blockForMaestro(f, "t3")
	f.transition("t2", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("t4", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("t4", graph.Event{Kind: graph.AttemptStarted})
	prior := f.e.newAttempt(f.task("t4"), nil)
	prior.entry = "implement"
	f.e.continued[taskKey{"g1", "t4"}] = prior
	if !f.e.canStart() || automaticMaestro(f.task("t3"), f.runs("t3")) == nil {
		t.Fatal("admission conditions are not enabled")
	}
	for range 3 {
		f.tick()
	}
	if len(f.runs("t2")) != 0 || len(f.runs("t4")) != 0 || len(runsAt(f.runs("t3"), "maestro")) != 0 {
		t.Fatal("waiting admitted work")
	}
	if f.e.continued[taskKey{"g1", "t4"}] != prior {
		t.Fatal("startup attempt discarded")
	}
	// Actions still commit during the wait.
	actions := maestroActions{ctx: f.ctx, engine: f.e}
	if err := actions.apply(func() error {
		return f.db.Answer(f.ctx, graph.TaskRef{GoalID: "g1", ID: "t3"}, "chosen", "maestro")
	}); err != nil {
		t.Fatal(err)
	}
	f.tick()
	if f.task("t3").Status != graph.ReadyStatus || len(f.runs("t3")) != 1 {
		t.Fatal("pending action was blocked or admitted a new run")
	}
}

func TestRebuildPendingWaitsForReadJobs(t *testing.T) {
	t.Parallel()
	for _, stage := range []string{"maestro", "goal_review"} {
		t.Run(stage, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			stagedBuild(f, "implement", 1, 0)
			j := &backgroundJob{done: make(chan error, 1), cancel: func() {}}
			if stage == "maestro" {
				f.e.maestro = j
			} else {
				f.e.goalReview = j
			}
			t.Cleanup(func() { f.e.maestro, f.e.goalReview = nil, nil })
			f.tick()
			j.done <- nil
			var next *ErrRestartInto
			if err := f.e.Tick(f.ctx); !errors.As(err, &next) {
				t.Fatal("completed read job still blocks", err)
			}
		})
	}
}

func TestRebuildPendingRebuildsOnNewHead(t *testing.T) {
	t.Parallel()
	t.Run("merged core", func(t *testing.T) {
		t.Parallel()
		pendingMergedHead(t)
	})
	for _, mode := range []string{"core", "docs", "failure", "during build"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			pendingHead(t, mode)
		})
	}
}

func pendingMergedHead(t *testing.T) {
	finishImplement := make(chan struct{})
	f, finishGate := newWaitingBuild(t, finishImplement, "core/merged.go")
	first := f.e.switching.binary
	close(finishImplement)
	awaitAttempt(t, f.e.active[taskKey{"g1", "t2"}])
	f.tick()
	goalHead := f.task("t2").MergedCommit
	if goalHead == "" || f.e.building != nil || f.e.switching.binary != first {
		t.Fatal("Goal merge triggered rebuild or failed to finish")
	}
	// Only bringing the Goal into project.branch makes its code buildable.
	if _, ok := f.git.(*fakeGit); ok {
		old := f.head()
		path, err := f.git.PrepareIntegration(f.ctx)
		if err != nil {
			t.Fatal(err)
		}
		next, err := f.git.Merge(f.ctx, path, old, goalHead)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.git.FastForwardCheckout(f.ctx, f.dir, next, old); err != nil {
			t.Fatal(err)
		}
	} else {
		f.gitCmd("merge", "--no-edit", goalHead)
	}
	head := f.branchHead("main")
	f.tick()
	if f.e.building == nil || f.e.building.head != head {
		t.Fatal("landed core did not rebuild")
	}
	awaitBuild(t, f.e.building)
	f.tick()
	close(finishGate)
	awaitAttempt(t, f.e.active[taskKey{"g1", "t1"}])
	next := switchBuild(t, f)
	if next.Binary == first || !strings.Contains(next.Binary, head[:12]) {
		t.Fatal("not switched to merged head binary", next.Binary)
	}
}

func pendingHead(t *testing.T, mode string) {
	f, finish := newWaitingBuild(t, nil)
	first, since := *f.e.switching, f.e.switching.since
	path := "core/next.go"
	if mode == "docs" {
		path = "docs/next.md"
	}
	commitBuildFile(f, path, "new head\n")
	head := f.head()
	if mode == "failure" {
		f.e.deps.BuildCommand = func(context.Context, string, []string, gate.Options) (gate.CommandResult, error) {
			return gate.CommandResult{}, errors.New("new head fails")
		}
	}
	f.tick()
	if mode == "docs" {
		if f.e.building != nil {
			t.Fatal("docs triggered build")
		}
	} else {
		if f.e.building == nil || f.e.building.head != head {
			t.Fatal("new head did not build")
		}
		if mode == "during build" {
			// The completed result is deliberately not collected until HEAD has moved.
			awaitBuild(t, f.e.building)
			commitBuildFile(f, "core/last.go", "last head\n")
			head = f.head()
			f.tick()
			if f.e.building == nil || f.e.building.head != head {
				t.Fatal("head moved during build was missed")
			}
		}
		awaitBuild(t, f.e.building)
		f.tick()
	}
	if !f.e.switching.since.Equal(since) {
		t.Fatal("cap clock restarted")
	}
	close(finish)
	awaitAttempt(t, f.e.active[taskKey{"g1", "t1"}])
	checkHeadSwitch(t, f, mode, head, first)
}

type failingBuildDiff struct {
	Git
}

func (g failingBuildDiff) BuildChanged(context.Context, string, string) (bool, error) {
	return false, errors.New("diff unavailable")
}

func TestRebuildPendingUnknownDiffWaits(t *testing.T) {
	t.Parallel()
	f, finish := newWaitingBuild(t, nil)
	commitBuildFile(f, "docs/next.md", "docs\n")
	f.e.deps.Git = failingBuildDiff{f.git}
	close(finish)
	awaitAttempt(t, f.e.active[taskKey{"g1", "t1"}])
	f.tick() // No active gate remains, but a failed diff is not a safe head.
	if f.e.switching == nil || f.e.building != nil {
		t.Fatal("unknown diff lost pending binary or launched build")
	}
	f.e.deps.Git = f.git
	switchBuild(t, f)
}

func checkHeadSwitch(t *testing.T, f *fixture, mode, head string, first buildReady) {
	next := switchBuild(t, f)
	wantHead, wantBinary := head, f.e.switching.binary
	if mode == "docs" || mode == "failure" {
		wantHead, wantBinary = first.head, first.binary
	}
	if next.Binary != wantBinary || !strings.Contains(next.Binary, wantHead[:12]) {
		t.Fatal(next.Binary, wantHead)
	}
	if readState(t, f).LastRestart.Reason != "rebuild: "+wantHead {
		t.Fatal("wrong binary head recorded")
	}
	if strings.Count(f.log.String(), "rebuild ready; waiting") != 1 {
		t.Fatal("wait entered twice")
	}
	if mode == "failure" && strings.Count(f.log.String(), "automatic rebuild failed") != 1 {
		t.Fatal("failure not logged once")
	}
}

func (g failingBuildDiff) GitRepo() *gitops.Repo { return repoFromGit(g.Git) }
