package testdir

import (
	"context"
	"fmt"
	"time"
)

// IdleContext cancels the operation when its event stream has been quiet for idle.
func IdleContext[T any](parent context.Context, events <-chan T, idle time.Duration) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancelCause(parent)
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
