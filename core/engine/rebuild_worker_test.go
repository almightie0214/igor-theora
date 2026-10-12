package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
)

func awaitBuild(t *testing.T, job *buildJob) {
	if job == nil {
		t.Fatal("rebuild did not launch a worker")
	}
	select {
	case out := <-job.done:
		job.done <- out
	case <-time.After(30 * time.Second):
		t.Fatal("rebuild worker did not finish")
	}
}

func awaitClockWait(t *testing.T, clock *testClock, count int) {
	deadline := time.NewTimer(30 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for clockWaitCount(clock) < count {
		select {
		case <-tick.C:
		case <-deadline.C:
			t.Fatal("engine did not wait for next tick")
		}
	}
}

func TestRebuildWorkerAllowsActionsAndCompletedAttempts(t *testing.T) {
	t.Parallel()
	f := newGitFixture(t, oneTask(), nil)
	f.deps.Revision = func() string { return f.base }
	entered, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	f.deps.BuildCommand = func(ctx context.Context, _ string, _ []string, _ gate.Options) (gate.CommandResult, error) {
		close(entered)
		select {
		case <-ctx.Done():
			return gate.CommandResult{}, ctx.Err()
		case <-release:
			return gate.CommandResult{}, errors.New("fixture build finished")
		}
	}
	f.e = New(f.deps)
	f.e.startAfter = f.clock.Now().Add(time.Hour)
	commitBuildFile(f, "core/change.go", "change\n")
	ticked := make(chan error, 1)
	go func() { ticked <- f.e.Tick(f.ctx) }()
	awaitSignal(t, entered)
	select {
	case err := <-ticked:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("tick waited for rebuild")
	}
	acted := make(chan error, 1)
	a := maestroActions{ctx: f.ctx, engine: f.e}
	go func() { acted <- a.apply(func() error { return nil }) }()
	select {
	case err := <-acted:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("Maestro action waited for rebuild")
	}
	f.e.startAfter = time.Time{}
	f.done()
	if f.task("t1").Status != graph.Done || len(f.e.active) != 0 || len(f.e.building.done) != 0 {
		t.Fatal("attempt collection did not progress while rebuild remained blocked")
	}
	// Stop cancels this worker; cancellation must also complete worktree cleanup.
	if err := f.e.stop(f.ctx); err != nil {
		t.Fatal(err)
	}
}

func TestRebuildWorkerShutdownCancelsAndWaits(t *testing.T) {
	t.Parallel()
	f := newGitFixture(t, oneTask(), nil)
	f.deps.Revision = func() string { return f.base }
	entered, canceled, finish := make(chan struct{}), make(chan struct{}), make(chan struct{})
	f.deps.BuildCommand = func(ctx context.Context, _ string, _ []string, _ gate.Options) (gate.CommandResult, error) {
		close(entered)
		<-ctx.Done()
		close(canceled)
		<-finish
		return gate.CommandResult{}, ctx.Err()
	}
	f.e = New(f.deps)
	f.e.startAfter = f.clock.Now().Add(time.Hour)
	commitBuildFile(f, "core/change.go", "change\n")
	f.tick()
	awaitSignal(t, entered)
	stopped := make(chan error, 1)
	go func() { stopped <- f.e.stop(f.ctx) }()
	awaitSignal(t, canceled)
	select {
	case err := <-stopped:
		t.Fatalf("shutdown returned before rebuild worker: %v", err)
	default:
	}
	close(finish)
	select {
	case err := <-stopped:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("shutdown did not wait for rebuild cleanup")
	}
	if _, err := os.Stat(filepath.Join(f.dir, ".theora", "worktrees", "build")); !os.IsNotExist(err) {
		t.Fatalf("build worktree survived shutdown: %v", err)
	}
}
