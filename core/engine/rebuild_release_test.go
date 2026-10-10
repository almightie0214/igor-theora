package engine

import (
	"context"
	"errors"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestRebuildPendingReleaseAfterSwitch(t *testing.T) {
	t.Parallel()
	t.Run("building admits and failure keeps release", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, oneTask(), nil)
		f.gitCmd("checkout", "-b", "release")
		f.write("core/ahead.go", "package ahead\n")
		f.gitCmd("add", "core/ahead.go")
		f.gitCmd("commit", "-qm", "release core")
		f.gitCmd("checkout", "main")
		f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
			return writeSubmit("core/change.go", "change\n"), nil
		})
		enableBuild(f)
		h := enableRelease(f)
		releaseEntered, buildEntered, finish := make(chan struct{}), make(chan struct{}), make(chan struct{})
		f.e.deps.Hosting = waitingHosting{h, releaseEntered}
		f.e.deps.BuildCommand = func(ctx context.Context, _ string, _ []string, _ gate.Options) (gate.CommandResult, error) {
			close(buildEntered)
			select {
			case <-finish:
				return gate.CommandResult{}, errors.New("fixture build failed")
			case <-ctx.Done():
				return gate.CommandResult{}, ctx.Err()
			}
		}
		prepareRelease(f)
		f.tick()
		// The tick after preparing project.branch admits release while a build runs.
		if f.e.building == nil || f.e.release == nil {
			t.Fatal("build held release trigger")
		}
		awaitSignal(t, buildEntered)
		awaitSignal(t, releaseEntered)
		close(finish)
		awaitBuild(t, f.e.building)
		f.tick()
		if f.e.switching != nil || len(releaseRuns(f)) != 1 {
			t.Fatal("build failure changed release")
		}
		if err := f.e.stop(f.ctx); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("pending defers to child startup", func(t *testing.T) {
		t.Parallel()
		finishImplement := make(chan struct{})
		f, finishGate := newWaitingBuild(t, finishImplement)
		h := enableRelease(f)
		f.gitCmd("branch", "release", "HEAD")
		close(finishImplement)
		awaitAttempt(t, f.e.active[taskKey{"g1", "t2"}])
		f.tick()
		close(finishGate)
		awaitAttempt(t, f.e.active[taskKey{"g1", "t1"}])
		switchBuild(t, f)
		if f.task("t1").Status != graph.Done || f.task("t2").Status != graph.Done {
			t.Fatal("goals not completed")
		}
		if len(releaseRuns(f)) != 0 || f.e.release != nil {
			t.Fatal("release started before switch")
		}
		f.gitCmd("merge", "--no-edit", "goal/g1")
		head := f.gitCmd("rev-parse", "HEAD")
		f.deps.Revision = func() string { return head }
		entered := make(chan struct{})
		f.deps.Hosting = waitingHosting{h, entered}
		f.e = New(f.deps)
		f.tick()
		awaitSignal(t, entered)
		// LatestMergedTask may be t2; look at both tasks' release runs.
		if len(runsAt(f.runs("t1"), "release"))+len(runsAt(f.runs("t2"), "release")) != 1 {
			t.Fatal("startup missed release")
		}
		if err := f.e.stop(f.ctx); err != nil {
			t.Fatal(err)
		}
	})
}
