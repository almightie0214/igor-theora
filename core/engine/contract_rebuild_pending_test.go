package engine

import (
	"context"
	"errors"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func (g waitingGate) Run(ctx context.Context, path string, commands [][]string, opts gate.Options) (gate.Report, error) {
	if filepath.Base(path) == "g1--t1--a1" {
		close(g.entered)
		select {
		case <-g.finish:
		case <-ctx.Done():
			return gate.Report{}, ctx.Err()
		}
	}
	return scriptGate{}.Run(ctx, path, commands, opts)
}

func awaitAttempt(f *fixture, j *job) {
	t := f.t
	select {
	case out := <-j.done:
		j.done <- out
	case <-f.waitCtx.Done():
		t.Fatal("attempt did not finish")
	}
}

func caseRebuildPendingCap(t *testing.T) {
	t.Parallel()
	f, _ := newWaitingBuild(t, nil)
	f.clock.advance(3*time.Minute - time.Nanosecond)
	f.tick()
	f.clock.advance(time.Nanosecond)
	switchBuild(t, f)
	gateRun := runsAt(f.runs("t1"), "gate")[0]
	if gateRun.Status != "interrupted" {
		t.Fatal(gateRun)
	}
	requireText(t, f.log.String(), `"level":"WARN"`, "rebuild wait cap reached")
}

type waitingGate struct {
	entered, finish chan struct{}
}

func newWaitingBuild(t *testing.T, finishImplement <-chan struct{}, paths ...string) (*fixture, chan struct{}) {
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"t1.txt"}}, {ID: "t2", Touches: []string{"t2.txt"}}}, nil)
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
	awaitSignal(t, f.waitCtx, entered)
	awaitSignal(t, f.waitCtx, g.entered)
	commitBuildFile(f, "core/change.go", "change\n")
	f.tick()
	awaitBuild(f, f.e.building)
	f.tick()
	if f.e.switching == nil || !strings.Contains(f.log.String(), "rebuild ready; waiting") {
		t.Fatal("did not enter wait", f.log.String())
	}
	return f, g.finish
}

func switchBuild(t *testing.T, f *fixture) *ErrRestartInto {
	err := f.e.Run(f.ctx)
	var next *ErrRestartInto
	if !errors.As(err, &next) {
		t.Fatalf("expected switch: %v", err)
	}
	return next
}

func caseRebuildPendingCandidate(t *testing.T) {
	t.Parallel()
	f, _ := newWaitingBuild(t, nil)
	headA := f.e.switching.head
	entered, finish := make(chan struct{}), make(chan struct{})
	f.e.deps.BuildCommand = func(ctx context.Context, _ string, argv []string, _ gate.Options) (gate.CommandResult, error) {
		if err := os.WriteFile(argv[3], []byte("partial B"), 0700); err != nil {
			return gate.CommandResult{}, err
		}
		close(entered)
		select {
		case <-finish:
		case <-ctx.Done():
		}
		return gate.CommandResult{ExitCode: 1}, nil
	}
	commitBuildFile(f, "core/change.go", "candidate B\n")
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	if body, err := os.ReadFile(f.deps.BinaryPath + ".new"); err != nil || string(body) != headA {
		t.Fatalf("building B changed A: %q %v", body, err)
	}
	close(finish)
	awaitBuild(f, f.e.building)
	f.tick()
	if body, err := os.ReadFile(f.deps.BinaryPath + ".new"); err != nil || string(body) != headA || f.e.switching.head != headA {
		t.Fatalf("failed B changed A: %q %v, switching %s", body, err, f.e.switching.head)
	}
	if _, err := os.Stat(f.deps.BinaryPath + ".build"); !os.IsNotExist(err) {
		t.Fatalf("failed B left build output: %v", err)
	}
	f.clock.advance(rebuildWaitCap)
	switchBuild(t, f)
}

func enableBuild(f *fixture) {
	f.deps.BinaryPath = filepath.Join(f.t.TempDir(), "theora")
	f.deps.Revision = func() string { return f.base }
	f.deps.BuildCommand = func(_ context.Context, _ string, argv []string, _ gate.Options) (gate.CommandResult, error) {
		if argv[0] == "go" {
			return gate.CommandResult{}, os.WriteFile(argv[3], []byte(strings.TrimPrefix(argv[5], "-X github.com/almightie0214/igor-theora/core/engine.BuildRevision=")), 0700)
		}
		body, err := os.ReadFile(argv[0])
		return gate.CommandResult{Stdout: body}, err
	}
	f.e = New(f.deps)
}
