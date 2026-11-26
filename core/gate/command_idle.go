package gate

import (
	"context"
	"fmt"
	"sync"
	"time"
)

type idleClock interface {
	Now() time.Time
	WithTimeout(context.Context, time.Duration) (context.Context, context.CancelFunc)
}

type wallClock struct{}

func (wallClock) Now() time.Time { return time.Now() }
func (wallClock) WithTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, d)
}

type idleWatch struct {
	mu    sync.Mutex
	last  time.Time
	clock idleClock
	limit time.Duration
	stop  context.CancelFunc
	done  chan struct{}
}

func startIdle(ctx context.Context, limit time.Duration, clock idleClock, cancel context.CancelCauseFunc) *idleWatch {
	if limit <= 0 {
		return nil
	}
	if clock == nil {
		clock = wallClock{}
	}
	watchCtx, stop := context.WithCancel(ctx)
	w := &idleWatch{last: clock.Now(), clock: clock, limit: limit, stop: stop, done: make(chan struct{})}
	go func() {
		defer close(w.done)
		for {
			w.mu.Lock()
			remaining := w.limit - w.clock.Now().Sub(w.last)
			if remaining <= 0 {
				if watchCtx.Err() == nil {
					cancel(fmt.Errorf("no output for %s: %w", limit, context.DeadlineExceeded))
				}
				w.mu.Unlock()
				return
			}
			w.mu.Unlock()
			wait, end := w.clock.WithTimeout(watchCtx, remaining)
			<-wait.Done()
			end()
			if watchCtx.Err() != nil {
				return
			}
		}
	}()
	return w
}

func (w *idleWatch) activity(data []byte) {
	if w == nil || len(data) == 0 {
		return
	}
	w.mu.Lock()
	w.last = w.clock.Now()
	w.mu.Unlock()
}

func (w *idleWatch) close() {
	if w != nil {
		w.stop()
		<-w.done
	}
}
