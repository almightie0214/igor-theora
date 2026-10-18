package engine

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func newSwitchWorkers(t *testing.T, secondStage string) (*fixture, []*attemptState, []context.Context) {
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"t1.txt"}}, {ID: "t2", Touches: []string{"t2.txt"}}}, nil)
	f.e.reset = true
	f.e.switching = &buildReady{binary: "ready", head: f.base, since: f.clock.Now()}
	var states []*attemptState
	var contexts []context.Context
	for i, id := range []string{"t1", "t2"} {
		f.transition(id, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
		f.transition(id, graph.Event{Kind: graph.AttemptStarted})
		a := f.e.newAttempt(f.task(id), nil)
		ctx, cancel := context.WithCancel(f.ctx)
		a.job = &job{task: a.task, cancel: cancel, done: make(chan outcome, 1)}
		f.e.active[taskKey{"g1", id}] = a.job
		stage := "implement"
		if i == 1 {
			stage = secondStage
		}
		if err := f.e.openStage(ctx, a, stage); err != nil {
			t.Fatal(err)
		}
		states, contexts = append(states, a), append(contexts, ctx)
	}
	t.Cleanup(func() {
		for _, a := range states {
			a.job.cancel()
		}
		clear(f.e.active)
	})
	return f, states, contexts
}

// The second worker's locked run mutex keeps the snapshot in progress. Wait
// until it owns stageMu before allowing either worker to attempt a transition.
func awaitStageSnapshot(t *testing.T, e *Engine) {
	deadline := time.NewTimer(90 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for {
		if !e.stageMu.TryLock() {
			return
		}
		e.stageMu.Unlock()
		select {
		case <-tick.C:
		case <-deadline.C:
			t.Fatal("switch snapshot did not acquire stage mutex")
		}
	}
}

func moveSwitchWorker(ctx context.Context, e *Engine, a *attemptState, first bool) error {
	if err := e.closeStage(context.WithoutCancel(ctx), a, nil, ""); err != nil {
		return err
	}
	if first {
		if err := e.stage(ctx, a, "capture", func() error { return nil }); err != nil {
			return err
		}
		return e.openStage(ctx, a, "gate")
	}
	a.round = 2
	if err := e.openStage(ctx, a, "implement"); err != nil {
		return err
	}
	return e.deps.Store.AppendEvent(ctx, a.runID, "model_request", `{}`, e.deps.Clock.Now())
}

func TestRebuildPendingSnapshotBlocksMixedStages(t *testing.T) {
	t.Parallel()
	f, states, contexts := newSwitchWorkers(t, "gate")
	a, b := states[0], states[1]
	b.job.mu.Lock()
	checked := make(chan error, 1)
	go func() { checked <- f.e.switchAttempts(f.ctx, []*job{a.job, b.job}) }()
	awaitStageSnapshot(t, f.e)
	started := make(chan struct{}, 2)
	moved := make(chan error, 2)
	for i, state := range states {
		go func(i int, state *attemptState) {
			started <- struct{}{}
			moved <- moveSwitchWorker(contexts[i], f.e, state, i == 0)
		}(i, state)
	}
	<-started
	<-started
	// A cannot move to gate, nor can B enter a requested fix implement, while
	// the safe-implement snapshot is being checked. This prevents a mixed view.
	select {
	case err := <-moved:
		t.Fatalf("worker advanced during snapshot: %v", err)
	default:
	}
	b.job.mu.Unlock()
	if err := <-checked; err != nil {
		t.Fatalf("unsafe gate allowed switch: %v", err)
	}
	for range 2 {
		if err := <-moved; err != nil {
			t.Fatal(err)
		}
	}
	f.tick() // A is now in gate, B in a requested round 2 implement: still unsafe.
	if a.job.last.stage != "gate" || b.job.last.stage != "implement" {
		t.Fatal("workers did not advance")
	}
	if contexts[0].Err() != nil || contexts[1].Err() != nil {
		t.Fatal("unsafe snapshot cancelled a worker")
	}
}

func TestRebuildPendingSnapshotCancelsBeforeTransitions(t *testing.T) {
	t.Parallel()
	f, states, contexts := newSwitchWorkers(t, "implement")
	a, b := states[0], states[1]
	// Show that both cancellation calls occur inside the same protected snapshot,
	// not later in Run.stop, where a completed implement could already open gate.
	cancelled := make(chan bool, 2)
	for _, state := range states {
		cancel := state.job.cancel
		state.job.cancel = func() {
			held := !f.e.stageMu.TryLock()
			if !held {
				f.e.stageMu.Unlock()
			}
			cancelled <- held
			cancel()
		}
	}
	// Cleanup must not invoke these channel-writing observations again.
	t.Cleanup(func() {
		for _, state := range states {
			state.job.cancel = func() {}
		}
	})
	b.job.mu.Lock()
	checked := make(chan error, 1)
	go func() { checked <- f.e.switchAttempts(f.ctx, []*job{a.job, b.job}) }()
	awaitStageSnapshot(t, f.e)
	started, moved := make(chan struct{}), make(chan error, 1)
	go func() {
		close(started)
		// A model may return submit successfully just as the switch is chosen.
		// Its close must become interrupted, and opening capture must be refused.
		moved <- moveSwitchWorker(contexts[0], f.e, a, true)
	}()
	awaitSignal(t, started)
	b.job.mu.Unlock()
	var next *ErrRestartInto
	if err := <-checked; !errors.As(err, &next) {
		t.Fatal("safe snapshot did not switch", err)
	}
	for range 2 {
		if held := <-cancelled; !held {
			t.Fatal("cancel outside snapshot")
		}
	}
	if err := <-moved; !errors.Is(err, context.Canceled) {
		t.Fatal("worker entered next stage", err)
	}
	if err := f.e.closeStage(context.WithoutCancel(contexts[1]), b, nil, ""); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"t1", "t2"} {
		runs := f.runs(id)
		if len(runs) != 1 || runs[0].Stage != "implement" || runs[0].Status != "interrupted" {
			t.Fatal(runs)
		}
	}
}
