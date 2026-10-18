package engine

import (
	"context"
	"errors"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"testing"
	"time"
)

func commitBuildFile(f *fixture, path, body string) {
	f.moveMain(f.commit(map[string]string{path: body}))
}

func awaitBuild(f *fixture, job *buildJob) {
	t := f.t
	if job == nil {
		t.Fatal("rebuild did not launch a worker")
	}
	select {
	case out := <-job.done:
		job.done <- out
	case <-f.waitCtx.Done():
		t.Fatal("rebuild worker did not finish")
	}
}

func caseRebuildWorkerAllowsActionsAndCompletedAttempts(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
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
	awaitSignal(t, f.waitCtx, entered)
	select {
	case err := <-ticked:
		if err != nil {
			t.Fatal(err)
		}
	case <-f.waitCtx.Done():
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
	case <-f.waitCtx.Done():
		t.Fatal("Maestro action waited for rebuild")
	}
	f.e.startAfter = time.Time{}
	f.done()
	if f.task("t1").Status != graph.Done || len(f.e.active) != 0 || len(f.e.building.done) != 0 {
		t.Fatal("attempt collection did not progress while rebuild remained blocked")
	}

	if err := f.e.stop(f.ctx); err != nil {
		t.Fatal(err)
	}
}
