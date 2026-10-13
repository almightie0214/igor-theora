package engine

import (
	"context"
	"time"
)

func (e *Engine) tickDone() {
	if e.deps.AfterTick != nil {
		e.deps.AfterTick()
	}
}

// Wake asks Run to read its inputs again. Concurrent signals coalesce.
func (e *Engine) Wake() {
	select {
	case e.wake <- struct{}{}:
	default:
	}
	if e.deps.AfterWake != nil {
		e.deps.AfterWake()
	}
}

func (e *Engine) wakeAfter(ctx context.Context, delay time.Duration) {
	go func() {
		if e.deps.Clock.Wait(ctx, delay) == nil {
			e.Wake()
		}
	}()
}

func (e *Engine) waitTick(ctx context.Context) error {
	timerCtx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	interval := e.settings().Limits.TickInterval
	go func() { done <- e.deps.Clock.Wait(timerCtx, interval) }()
	defer cancel()
	select {
	case <-ctx.Done():
		cancel()
		<-done
		return ctx.Err()
	case <-e.wake:
		cancel()
		<-done
		return ctx.Err()
	case err := <-done:
		return err
	}
}
