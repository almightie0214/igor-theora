package engine

import (
	"context"
	"errors"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"testing"
	"testing/synctest"
)

func caseEngineWakesOnStageCompletion(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseEngineWakesOnStageCompletion)
}

func bubblecaseEngineWakesOnStageCompletion(t *testing.T) {

	f := newFixture(t, oneTask(), nil)

	entered, release := make(chan struct{}), make(chan struct{})
	f.provider.set("T-1/implementer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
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
	awaitWakeState(f, states, "running")
	close(release)
	awaitWakeState(f, states, "failed")

}

func runForWake(t *testing.T, f *fixture) <-chan string {
	states := make(chan string, 64)
	f.deps.AfterTick = func() {
		runs, err := f.db.Runs(context.Background(), graph.TaskRef{GoalID: "G-1", ID: "T-1"}, nil)
		implement := runsAt(runs, "implement")
		if err == nil && len(implement) != 0 {
			states <- implement[len(implement)-1].Status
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

func awaitWakeState(f *fixture, states <-chan string, want string) {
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
