package testdir

import (
	"context"
	"fmt"
	"time"
)

// IdleContext cancels after a quiet interval with no process I/O.
// Sample once on entry and only at the idle deadline thereafter.
func IdleContext[T any](parent context.Context, events <-chan T, idle time.Duration, activity func() (uint64, error)) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancelCause(parent)
	stop := WatchIdle(ctx, events, idle, activity, cancel)
	return ctx, func() {
		cancel(nil)
		stop()
	}
}

// WatchIdle can be disarmed without canceling a stream after its handshake.
func WatchIdle[T any](parent context.Context, events <-chan T, idle time.Duration, activity func() (uint64, error), fail func(error)) func() {
	var previous uint64
	if activity != nil {
		n, err := activity()
		if err != nil {
			fail(err)
			return func() {}
		}
		previous = n
	}
	ctx, cancel := context.WithCancel(parent)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		last := time.Now()
		timer := time.NewTimer(idle)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case _, ok := <-events:
				if ok {
					last = time.Now()
					timer.Reset(idle)
				} else {
					events = nil
				}
			case <-timer.C:
				if activity != nil {
					n, err := activity()
					if err != nil {
						fail(err)
						return
					}
					if n != previous {
						previous = n
						last = time.Now()
						timer.Reset(idle)
						continue
					}
				}
				fail(fmt.Errorf("no progress for %s (last progress observed %s)", idle, last.Format(time.RFC3339Nano)))
				return
			}
		}
	}()
	return func() {
		cancel()
		<-stopped
	}
}

// OutputActivity coalesces output writes into wakeups for an idle wait.
type OutputActivity chan struct{}

func (a OutputActivity) Write(data []byte) (int, error) {
	if len(data) > 0 {
		select {
		case a <- struct{}{}:
		default:
		}
	}
	return len(data), nil
}
