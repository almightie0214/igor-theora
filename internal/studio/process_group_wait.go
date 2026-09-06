package studio

import (
	"context"
	"time"
)

// observe must use non-reaping child observation. This sole owner signals the
// group before reap; no cancellation goroutine may signal a recycled PGID.
func settleProcessGroup(ctx context.Context, r *processReceipt, observe func() (bool, error), stop func() error, reap func() processExit) {
	stopped := false
	for {
		exited, err := observe()
		if err != nil {
			// An observation failure cannot establish numeric group ownership.
			r.DescendantError = err.Error()
			break
		}
		if exited {
			if err := stop(); err != nil {
				r.DescendantError = err.Error()
			}
			break
		}
		if !stopped && ctx.Err() != nil {
			stopped = true
			r.StopReason = "canceled"
			if ctx.Err() == context.DeadlineExceeded {
				r.StopReason = "timeout"
			}
			if err := stop(); err != nil {
				r.SignalError = err.Error()
			}
		}
		time.Sleep(time.Millisecond)
	}
	exit := reap()
	r.Exited, r.ExitCode = exit.Exited, exit.Code
	if exit.Err != nil {
		r.WaitError = exit.Err.Error()
	}
	if r.DescendantError == "" {
		r.DescendantError = "Linux group escape cannot be excluded"
	}
}
