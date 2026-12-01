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
	case e.chat.wake <- struct{}{}:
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
	e.retry.mu.Lock()
	defer e.retry.mu.Unlock()
	return !e.deps.Clock.Now().Before(e.retry.at[key])
}

func (e *Engine) retryLater(key string) {
	e.retry.mu.Lock()
	defer e.retry.mu.Unlock()
	if e.deps.Clock.Now().Before(e.retry.at[key]) {
		return
	}
	if e.retry.at == nil {
		e.retry.at = map[string]time.Time{}
	}
	e.retry.at[key] = e.deps.Clock.Now().Add(time.Minute)
	e.wakeInRun(e.retry.at[key].Sub(e.deps.Clock.Now()))
}

func (e *Engine) lockMerge(ctx context.Context, owner mergeLockOwner) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case e.mergeMu <- struct{}{}:
		e.recordMergeLock(owner)
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (e *Engine) tryLockMerge(owner mergeLockOwner) bool {
	select {
	case e.mergeMu <- struct{}{}:
		e.recordMergeLock(owner)
		return true
	default:
		return false
	}
}

// unlockMerge clears the recorded holder while this owner still holds the channel, so a new owner records after it.
func (e *Engine) unlockMerge() {
	e.recordMergeLock(mergeLockOwner{})
	select {
	case <-e.mergeMu:
	default:
		panic("engine: unlock of unlocked merge lock")
	}
	e.Wake()
}

// mergeLockOwner names who holds the lock: a Task with its run, or the kind of work that is not a Task.
type mergeLockOwner struct {
	Holder string
	Run    int64
}

// recordMergeLock publishes the holder in this project's run.state; the writer clears it on unlock.
func (e *Engine) recordMergeLock(owner mergeLockOwner) {
	e.snapshot.mu.Lock()
	defer e.snapshot.mu.Unlock()
	var next *mergeLockState
	if owner.Holder != "" {
		next = &mergeLockState{Holder: owner.Holder, Run: owner.Run, Since: e.deps.Clock.Now().UTC()}
	}
	if next == nil && e.snapshot.state.MergeLock == nil {
		return
	}
	e.snapshot.state.MergeLock = next
	e.writeStateLocked()
}

func (e *Engine) waitTick(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-e.wake:
		return ctx.Err()
	}
}
