package engine

import (
	"context"
	"fmt"
	"sync"
)

// backgroundJob is shared by the seven background slots. Tick owns slot
// creation and collection under e.mu; workers only send their completion.
type backgroundJob struct {
	cancel         context.CancelFunc
	done           chan error
	mu             sync.Mutex
	runID          int64        // observation for the rebuild waiting log
	chatID, turnID int64        // populated only by the designer job
	poll           func() error // Goal review Task cancellation and durable completion
	userStop       bool         // protected by mu; distinct from parent cancellation
}

// startBackground publishes the prepared metadata and slot before work can run.
// The caller owns admission and persistence under e.mu; workers never clear slots.
func (e *Engine) startBackground(ctx context.Context, slot **backgroundJob, j *backgroundJob, work func(context.Context) error) {
	workCtx, cancel := context.WithCancel(ctx)
	j.cancel, j.done = cancel, make(chan error, 1)
	*slot = j
	go func() {
		defer cancel()
		j.done <- work(workCtx)
		e.Wake()
	}()
}

// collectBackground consumes a completed result once, including errors.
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
			return err
		}
		*slot = nil
		return err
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
