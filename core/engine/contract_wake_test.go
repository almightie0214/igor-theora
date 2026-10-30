package engine

import (
	"context"
	"errors"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"testing"
)

func caseEngineWakesOnStageCompletion(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.deps.Limits.MaxAttempts = 1
	entered, release := make(chan struct{}), make(chan struct{})
	f.provider.set("t1/implementer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		close(entered)
		select {
		case <-release:
			return codex.Response{}, errors.New("stage failed")
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	})
	states := runForWake(t, f)
	awaitSignal(t, f.waitCtx, entered)
	awaitWakeState(f, states, graph.Running)
	close(release)
	awaitWakeState(f, states, graph.Blocked)

}

func caseMaestroActionsWakeOnlyAfterSuccess(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	a := maestroActions{ctx: f.ctx, engine: f.e, task: graph.TaskRef{GoalID: "g1", ID: "t1"}}
	if err := a.Retry(""); err == nil {
		t.Fatal("retry of pending Task succeeded")
	}
	if len(f.e.wake) != 0 {
		t.Fatal("failed write emitted wake")
	}
	if err := a.CloseGoal("split"); err != nil {
		t.Fatal(err)
	}
	if task := f.task("t1"); task.Status != graph.Blocked || len(f.e.wake) != 1 {
		t.Fatalf("commit and wake: %+v, %d", task, len(f.e.wake))
	}
	f.e.Wake()
	if len(f.e.wake) != 1 {
		t.Fatal("wake signals did not coalesce")
	}
}

func runForWake(t *testing.T, f *fixture) <-chan graph.Status {
	states := make(chan graph.Status, 64)
	f.deps.AfterTick = func() {
		task, err := f.db.Task(context.Background(), graph.TaskRef{GoalID: "g1", ID: "t1"})
		if err == nil {
			states <- task.Status
		}
	}
	watchWakeRun(t, f)
	return states
}

func watchWakeRun(t *testing.T, f *fixture) {
	f.e = New(f.deps)
	prepareAttemptChoices(t, f)
	done := make(chan error, 1)
	go func() { done <- f.e.Run(f.ctx) }()
	t.Cleanup(func() {
		f.cancel()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Errorf("Run: %v", err)
			}
		case <-f.waitCtx.Done():
			t.Error("Run did not stop")
		}
	})
}

func awaitWakeState(f *fixture, states <-chan graph.Status, want graph.Status) {
	t := f.t
	for {
		select {
		case status := <-states:
			if status == want {
				return
			}
		case <-f.waitCtx.Done():
			t.Fatalf("no wake applied %s", want)
		}
	}
}
