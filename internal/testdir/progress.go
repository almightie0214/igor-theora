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
	var previous uint64
	if activity != nil {
		n, err := activity()
		if err != nil {
			cancel(err)
			return ctx, func() {}
		}
		previous = n
	}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		timer := time.NewTimer(idle)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case _, ok := <-events:
				if ok {
					timer.Reset(idle)
				} else {
					events = nil
				}
			case <-timer.C:
				if activity != nil {
					n, err := activity()
					if err != nil {
						cancel(err)
						return
					}
					if n != previous {
						previous = n
						timer.Reset(idle)
						continue
					}
				}
				cancel(fmt.Errorf("no progress for %s", idle))
				return
			}
		}
	}()
	return ctx, func() {
		cancel(nil)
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
