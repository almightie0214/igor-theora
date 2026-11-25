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

// Concurrent signals coalesce.
func (e *Engine) Wake() {
	e.notifyAnswers()
	select {
	case e.chatWake <- struct{}{}:
	default:
	}
	select {
	case e.wake <- struct{}{}:
	default:
	}
	if e.deps.AfterWake != nil {
		e.deps.AfterWake()
	}
}

func (e *Engine) wakeAfter(ctx context.Context, delay time.Duration) context.CancelFunc {
	ctx, cancel := context.WithCancel(ctx)
	at := e.deps.Clock.Now().Add(delay)
	go func() {
		defer cancel()
		if e.deps.Clock.Wait(ctx, at.Sub(e.deps.Clock.Now())) == nil && ctx.Err() == nil {
			e.Wake()
		}
	}()
	return cancel
}

func (e *Engine) wakeInRun(delay time.Duration) context.CancelFunc {
	e.providerMu.Lock()
	ctx := e.runCtx
	e.providerMu.Unlock()
	if ctx == nil {
		return nil
	}
	return e.wakeAfter(ctx, delay)
}

func (e *Engine) retryReady(key string) bool {
	e.retryMu.Lock()
	defer e.retryMu.Unlock()
	return !e.deps.Clock.Now().Before(e.retryAt[key])
}

func (e *Engine) retryLater(key string) {
	e.retryMu.Lock()
	defer e.retryMu.Unlock()
	if e.deps.Clock.Now().Before(e.retryAt[key]) {
		return
	}
	if e.retryAt == nil {
		e.retryAt = map[string]time.Time{}
	}
	e.retryAt[key] = e.deps.Clock.Now().Add(time.Minute)
	e.wakeInRun(e.retryAt[key].Sub(e.deps.Clock.Now()))
}

func (e *Engine) lockMerge(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case e.mergeMu <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (e *Engine) tryLockMerge() bool {
	select {
	case e.mergeMu <- struct{}{}:
		return true
	default:
		return false
	}
}

func (e *Engine) unlockMerge() {
	select {
	case <-e.mergeMu:
	default:
		panic("engine: unlock of unlocked merge lock")
	}
	e.Wake()
}

func (e *Engine) waitTick(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-e.wake:
		return ctx.Err()
	}
}
