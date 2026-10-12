package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
)

type waitingGate struct {
	entered, finish chan struct{}
}

func (g waitingGate) Run(ctx context.Context, path string, commands [][]string, opts gate.Options) (gate.Report, error) {
	if filepath.Base(path) == "g1--t1--a1" {
		close(g.entered)
		select {
		case <-g.finish:
		case <-ctx.Done():
			return gate.Report{}, ctx.Err()
		}
	}
	return CommandGate{}.Run(ctx, path, commands, opts)
}

func enableBuild(f *fixture) {
	f.deps.Revision = func() string { return f.base }
	f.deps.BuildCommand = func(_ context.Context, _ string, argv []string, _ gate.Options) (gate.CommandResult, error) {
		if argv[0] == "go" {
			return gate.CommandResult{}, os.WriteFile(argv[3], []byte("binary"), 0700)
		}
		return gate.CommandResult{}, nil
	}
	f.e = New(f.deps)
}

func newWaitingBuild(t *testing.T, finishImplement <-chan struct{}, paths ...string) (*fixture, chan struct{}) {
	f := newGitFixture(t, []graph.Task{{ID: "t1", Touches: []string{"t1.txt"}}, {ID: "t2", Touches: []string{"t2.txt"}}}, nil)
	g := waitingGate{make(chan struct{}), make(chan struct{})}
	f.deps.Gate = g
	enableBuild(f)
	entered := make(chan struct{})
	path := "t2.txt"
	if len(paths) > 0 {
		path = paths[0]
	}
	f.provider.set("t2/implementer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		close(entered)
		select {
		case <-finishImplement:
			return writeSubmit(path, "done\n"), nil
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	})
	f.tick()
	awaitSignal(t, entered)
	awaitSignal(t, g.entered)
	commitBuildFile(f, "core/change.go", "change\n")
	f.tick()
	awaitBuild(t, f.e.building)
	f.tick()
	if f.e.switching == nil || !strings.Contains(f.log.String(), "rebuild ready; waiting") {
		t.Fatal("did not enter wait", f.log.String())
	}
	return f, g.finish
}

func awaitAttempt(t *testing.T, j *job) {
	select {
	case out := <-j.done:
		j.done <- out
	case <-time.After(30 * time.Second):
		t.Fatal("attempt did not finish")
	}
}

func switchBuild(t *testing.T, f *fixture) *ErrRestartInto {
	err := f.e.Run(f.ctx)
	var next *ErrRestartInto
	if !errors.As(err, &next) {
		t.Fatalf("expected switch: %v", err)
	}
	return next
}

func TestRebuildWaitsForGateBeforeSwitch(t *testing.T) {
	t.Parallel()
	f, finish := newWaitingBuild(t, nil)
	f.tick()
	if runsAt(f.runs("t1"), "gate")[0].Status != "running" {
		t.Fatal("gate interrupted")
	}
	close(finish)
	awaitAttempt(t, f.e.active[taskKey{"g1", "t1"}])
	switchBuild(t, f)
	if f.task("t1").Status != graph.Done {
		t.Fatal("gate chain not collected")
	}
	runs := runsAt(f.runs("t2"), "implement")
	if len(runs) != 1 || runs[0].Status != "interrupted" {
		t.Fatal(runs)
	}
}

func TestRebuildPendingFinishesChain(t *testing.T) {
	// Sequential: Both Tasks share a pending build switch that must wait for their chains to finish.
	t.Parallel()
	finishImplement := make(chan struct{})
	f, finishGate := newWaitingBuild(t, finishImplement)
	close(finishImplement)
	awaitAttempt(t, f.e.active[taskKey{"g1", "t2"}])
	f.tick() // t1's gate still prevents switching; collect t2's merge.
	if f.task("t2").Status != graph.Done {
		t.Fatal("implement did not finish its chain")
	}
	for _, stage := range []string{"implement", "capture", "gate", "review", "merge"} {
		runs := runsAt(f.runs("t2"), stage)
		if len(runs) == 0 || runs[0].Status != "succeeded" {
			t.Fatalf("%s: %+v", stage, runs)
		}
	}
	close(finishGate)
	awaitAttempt(t, f.e.active[taskKey{"g1", "t1"}])
	switchBuild(t, f)
	if f.task("t1").Status != graph.Done {
		t.Fatal("remaining chain not merged")
	}
}

func TestRebuildPendingCap(t *testing.T) {
	t.Parallel()
	f, _ := newWaitingBuild(t, nil)
	f.clock.advance(30*time.Minute - time.Nanosecond)
	f.tick()
	f.clock.advance(time.Nanosecond)
	switchBuild(t, f)
	gateRun := runsAt(f.runs("t1"), "gate")[0]
	if gateRun.Status != "interrupted" {
		t.Fatal(gateRun)
	}
	requireText(t, f.log.String(), `"level":"WARN"`, "rebuild wait cap reached")
}

func TestRebuildPendingCtrlC(t *testing.T) {
	t.Parallel()
	f, _ := newWaitingBuild(t, nil)
	f.cancel()
	err := f.e.Run(f.ctx)
	var next *ErrRestartInto
	if !errors.Is(err, context.Canceled) || errors.As(err, &next) {
		t.Fatal(err)
	}
	if readState(t, f).LastRestart != nil {
		t.Fatal("Ctrl+C recorded switch")
	}
}
