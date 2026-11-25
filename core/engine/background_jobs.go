package engine

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// Completion errors belong to the worker's execution and recording contexts, not the collecting Run.
type workerFault struct{ error }

func (e *workerFault) Unwrap() error { return e.error }

func workerError(err error) error {
	if err == nil {
		return nil
	}
	return &workerFault{err}
}

// The admitting loop owns slot creation and collection; workers only send completion.
type backgroundJob struct {
	cancel         context.CancelFunc
	done           chan error
	mu             sync.Mutex
	runID          int64
	since          time.Time
	chatID, turnID int64     // populated only by the designer job
	chatWait       *chatWait // handed to the owner by done
	checkRequest   int64     // populated only by the landing check job
	poll           func() error
	userStop       bool // protected by mu; distinct from parent cancellation
}

// The caller serializes admission and persistence; workers never clear slots.
func (e *Engine) startBackground(ctx context.Context, slot **backgroundJob, j *backgroundJob, work func(context.Context) error) {
	workCtx, cancel := context.WithCancel(context.WithValue(ctx, modelSettingsKey{}, e.settings()))
	j.cancel, j.done = cancel, make(chan error, 1)
	j.since = e.deps.Clock.Now().UTC()
	*slot = j
	go func() {
		defer cancel()
		j.done <- work(workCtx)
		e.Wake()
	}()
}

func (e *Engine) background() []workState {
	var work []workState
	for _, slot := range e.backgroundSlots() {
		if j := *slot.job; j != nil {
			j.mu.Lock()
			work = append(work, workState{Stage: slot.stage, Run: j.runID, Since: j.since})
			j.mu.Unlock()
		}
	}
	return work
}

func collectBackground(slot **backgroundJob) error {
	if *slot == nil {
		return nil
	}
	if (*slot).poll != nil {
		if err := (*slot).poll(); err != nil {
			return err // Keep ownership when Task finalization cannot be confirmed.
		}
	}
	select {
	case err := <-(*slot).done:
		if (*slot).poll != nil {
			if finalErr := (*slot).poll(); finalErr != nil {
				(*slot).done <- err
				return finalErr
			}
		}
		if err != nil && (*slot).poll != nil {
			(*slot).done <- err
			return workerError(err)
		}
		*slot = nil
		return workerError(err)
	default:
		return nil
	}
}

// waitBackground leaves completion results available for the final tick.
func waitBackground(ctx context.Context, jobs ...*backgroundJob) error {
	for _, j := range jobs {
		if j == nil {
			continue
		}
		select {
		case err := <-j.done:
			j.done <- err
		case <-ctx.Done():
			return fmt.Errorf("read job shutdown exceeded 30s: %w", ctx.Err())
		}
	}
	return nil
}
