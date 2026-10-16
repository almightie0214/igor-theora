package engine

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestWakeCallsAfterWake(t *testing.T) {
	t.Parallel()
	calls := 0
	e := &Engine{wake: make(chan struct{}, 1)}
	e.deps.AfterWake = func() {
		calls++
		if len(e.wake) != 1 {
			t.Error("AfterWake ran before the channel send")
		}
	}
	e.Wake()
	e.Wake() // The second send coalesces, but the observer still runs.
	if calls != 2 || len(e.wake) != 1 {
		t.Fatalf("calls=%d queued=%d, want 2 and 1", calls, len(e.wake))
	}
	e.deps.AfterWake = nil
	e.Wake()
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
	f.deps.Limits.TickInterval = time.Hour
	f.e = New(f.deps)
	done := make(chan error, 1)
	go func() { done <- f.e.Run(f.ctx) }()
	t.Cleanup(func() {
		f.cancel()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Errorf("Run: %v", err)
			}
		case <-time.After(30 * time.Second):
			t.Error("Run did not stop")
		}
	})
}

func awaitWakeState(t *testing.T, states <-chan graph.Status, want graph.Status) {
	deadline := time.NewTimer(30 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case status := <-states:
			if status == want {
				return
			}
		case <-deadline.C:
			t.Fatalf("no tick applied %s before tick_interval", want)
		}
	}
}

func TestEngineWakesOnStageCompletion(t *testing.T) {
	t.Parallel()
	f := newGitFixture(t, oneTask(), nil)
	entered, release := make(chan struct{}), make(chan struct{})
	f.provider.set("t1/implementer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		close(entered)
		select {
		case <-release:
			return response(toolCall("ask_user", map[string]any{"question": "Choose?"})), nil
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	})
	states := runForWake(t, f)
	awaitSignal(t, entered)
	awaitWakeState(t, states, graph.Running)
	awaitClockWait(t, f.clock, 1)
	close(release)
	awaitWakeState(t, states, graph.Blocked)
	// No clock advance: only the stage's completion can have caused collection.
}

func TestEngineWakesOnBackoffExpiry(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	entered := make(chan struct{})
	f.provider.set("t1/implementer", func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return codex.Response{}, codex.ErrProviderUnavailable
		}
		close(entered)
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	states := runForWake(t, f)
	awaitWakeState(t, states, graph.ReadyStatus)
	awaitClockWait(t, f.clock, 3) // initial wait, backoff timer, post-completion wait
	f.clock.advance(time.Minute)
	awaitSignal(t, entered)
	if f.provider.count("t1/implementer") != 2 {
		t.Fatal("backoff did not admit the next request")
	}
}

func TestEngineWakesOnMaestroCompletion(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("ask_user", map[string]any{"question": "Choose?"})), nil
	})
	entered, release, collected := make(chan struct{}), make(chan struct{}), make(chan struct{}, 1)
	f.provider.set("t1/maestro", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		close(entered)
		select {
		case <-release:
			return response(toolCall("escalate", map[string]any{"reason": "Ask the operator", "to": "human"})), nil
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	})
	f.deps.AfterTick = func() {
		if f.e.maestro == nil && f.provider.count("t1/maestro") > 0 {
			select {
			case collected <- struct{}{}:
			default:
			}
		}
	}
	watchWakeRun(t, f)
	awaitSignal(t, entered)
	close(release)
	awaitSignal(t, collected)
	// Only completion (not the fallback clock) could collect the Maestro job.
}

func TestBuildCompletionEmitsWake(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.deps.Revision = func() string { return f.base }
	entered, release := make(chan struct{}), make(chan struct{})
	f.deps.BuildCommand = func(ctx context.Context, _ string, _ []string, _ gate.Options) (gate.CommandResult, error) {
		close(entered)
		select {
		case <-release:
			return gate.CommandResult{}, errors.New("scripted build error")
		case <-ctx.Done():
			return gate.CommandResult{}, ctx.Err()
		}
	}
	f.e = New(f.deps)
	f.e.startAfter = f.clock.Now().Add(time.Hour)
	f.tick()
	commitBuildFile(f, "core/change.go", "change\n")
	f.tick()
	awaitSignal(t, entered)
	close(release)
	awaitSignal(t, f.e.wake)
	f.tick()
	if f.e.building != nil {
		t.Fatal("build outcome was not available before its wake")
	}
}

func TestMaestroActionsWakeOnlyAfterSuccess(t *testing.T) {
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
