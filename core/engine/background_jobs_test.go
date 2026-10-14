package engine

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestBackgroundCollect(t *testing.T) {
	t.Parallel()
	var slot *backgroundJob
	if err := collectBackground(&slot); err != nil || slot != nil {
		t.Fatal("nil slot", slot, err)
	}
	j := &backgroundJob{done: make(chan error, 1)}
	slot = j
	if err := collectBackground(&slot); err != nil || slot != j {
		t.Fatal("pending slot", slot, err)
	}
	for _, result := range []error{nil, errors.New("work failed")} {
		slot = j
		j.done <- result
		if err := collectBackground(&slot); err != result || slot != nil {
			t.Fatal("completed slot", slot, err)
		}
		if len(j.done) != 0 {
			t.Fatal("result was not consumed")
		}
		if err := collectBackground(&slot); err != nil || slot != nil {
			t.Fatal("result returned twice", slot, err)
		}
	}
	// Reusing the channel above also checks that collection does not close it.
}

func TestBackgroundCollectOrder(t *testing.T) {
	t.Parallel()
	names := []string{"brief", "designer", "cardSync", "retro", "maestro", "goalReview", "curator", "success"}
	for stop, name := range names {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := &Engine{}
			slots := []**backgroundJob{&e.brief, &e.designer, &e.cardSync, &e.retro, &e.maestro, &e.goalReview, &e.curator}
			jobs := make([]*backgroundJob, len(slots))
			results := make([]error, len(slots))
			for i, slot := range slots {
				j := &backgroundJob{done: make(chan error, 1)}
				jobs[i], *slot = j, j
				if i >= stop {
					results[i] = fmt.Errorf("slot %d failed", i)
				}
				j.done <- results[i]
			}
			var want error
			if stop < len(slots) {
				want = results[stop]
			}
			if err := e.collectCompleted(context.Background()); err != want {
				t.Fatal("first result", err, want)
			}
			for i, slot := range slots {
				wantJob, wantLen := jobs[i], 1
				if i <= stop {
					wantJob, wantLen = nil, 0
				}
				if *slot != wantJob || len(jobs[i].done) != wantLen {
					t.Fatalf("slot %d collection boundary is wrong", i)
				}
			}
			// Later results survive for subsequent ticks, each returned once.
			for i := stop + 1; i < len(slots); i++ {
				if err := e.collectCompleted(context.Background()); err != results[i] || *slots[i] != nil {
					t.Fatal("next result", i, err)
				}
			}
			if err := e.collectCompleted(context.Background()); err != nil {
				t.Fatal("result returned twice", err)
			}
		})
	}
}

func TestBackgroundCollectAttemptFirst(t *testing.T) {
	t.Parallel()
	want := errors.New("attempt failed")
	j := &job{done: make(chan outcome, 1)}
	j.done <- outcome{err: want}
	e := &Engine{active: map[taskKey]*job{{"g1", "t1"}: j}}
	slots := []**backgroundJob{&e.brief, &e.designer, &e.cardSync, &e.retro, &e.maestro, &e.goalReview, &e.curator}
	for _, slot := range slots {
		*slot = &backgroundJob{done: make(chan error, 1)}
		(*slot).done <- nil
	}
	if err := e.collectCompleted(context.Background()); err != want || len(e.active) != 0 {
		t.Fatal("attempt result", err)
	}
	for _, slot := range slots {
		if *slot == nil || len((*slot).done) != 1 {
			t.Fatal("background slot collected after attempt error")
		}
	}
	if err := e.collectCompleted(context.Background()); err != nil {
		t.Fatal("attempt error returned twice", err)
	}
}

// Done signals when waitBackground has reached its select. The test Clock's
// timeout uses cancellation, so endErr can model a deadline's Err explicitly.
type backgroundWaitContext struct {
	context.Context
	entered chan struct{}
	endErr  error
}

func (c backgroundWaitContext) Done() <-chan struct{} {
	select {
	case c.entered <- struct{}{}:
	default:
	}
	return c.Context.Done()
}

func (c backgroundWaitContext) Err() error {
	if c.Context.Err() != nil && c.endErr != nil {
		return c.endErr
	}
	return c.Context.Err()
}

func backgroundWaitResult(t *testing.T, done <-chan error) error {
	select {
	case err := <-done:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("background wait did not finish")
		return nil
	}
}

func TestBackgroundWait(t *testing.T) {
	t.Parallel()
	t.Run("completion", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := newClock().WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := waitBackground(ctx, nil); err != nil {
			t.Fatal("nil job", err)
		}
		for _, result := range []error{nil, errors.New("work failed")} {
			j := &backgroundJob{done: make(chan error, 1)}
			entered, done := make(chan struct{}, 1), make(chan error, 1)
			go func() { done <- waitBackground(backgroundWaitContext{Context: ctx, entered: entered}, nil, j, nil) }()
			awaitSignal(t, entered)
			select {
			case err := <-done:
				t.Fatal("pending job did not block", err)
			default:
			}
			j.done <- result
			if err := backgroundWaitResult(t, done); err != nil {
				t.Fatal("wait consumed worker error", err)
			}
			if err := waitBackground(ctx, j); err != nil || len(j.done) != 1 {
				t.Fatal("repeat wait lost result", err)
			}
			slot := j
			if err := collectBackground(&slot); err != result || slot != nil {
				t.Fatal("collection after wait", slot, err)
			}
		}
	})
	for _, cause := range []error{context.Canceled, context.DeadlineExceeded} {
		t.Run(cause.Error(), func(t *testing.T) {
			t.Parallel()
			clock := newClock()
			ctx, cancel := clock.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			j := &backgroundJob{done: make(chan error, 1)}
			entered, done := make(chan struct{}, 1), make(chan error, 1)
			firstResult := errors.New("earlier job failed")
			first := &backgroundJob{done: make(chan error, 1)}
			first.done <- firstResult
			entered = make(chan struct{}, 2)
			go func() { done <- waitBackground(backgroundWaitContext{ctx, entered, cause}, nil, first, j) }()
			awaitSignal(t, entered)
			awaitSignal(t, entered)
			if cause == context.DeadlineExceeded {
				clock.advance(30 * time.Second)
			} else {
				cancel()
			}
			err := backgroundWaitResult(t, done)
			if !errors.Is(err, cause) || err.Error() != "read job shutdown exceeded 30s: "+cause.Error() {
				t.Fatal("shutdown error", err)
			}
			if err := collectBackground(&first); err != firstResult || first != nil {
				t.Fatal("earlier result lost on cancellation", first, err)
			}
			slot := j
			if err := collectBackground(&slot); err != nil || slot != j || len(j.done) != 0 {
				t.Fatal("cancelled wait consumed pending slot", slot, err)
			}
			result := errors.New("finished after wait cancelled")
			j.done <- result
			if err := collectBackground(&slot); err != result || slot != nil {
				t.Fatal("later completion lost", slot, err)
			}
		})
	}
}
