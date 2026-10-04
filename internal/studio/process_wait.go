package studio

import "context"

type processExit struct {
	Exited bool
	Code   int
	Err    error
}

// Local cleanup requires child exit, descendant joining and stdio drain.
// These observations do not establish the command's semantic success.
func processWriterEnded(r processReceipt) bool {
	return (r.Activated || r.PID != 0) && r.Exited && r.DescendantsCleared && r.DrainComplete && r.WaitError == "" && r.DescendantError == ""
}

// Only this owner waits and publishes exit evidence. A stop request or failed
// signal never substitutes for Wait; descendant settlement remains separate.
func settleProcess(ctx context.Context, r *processReceipt, wait func() processExit, stop func() error) {
	done := make(chan processExit, 1)
	go func() { done <- wait() }()
	var exit processExit
	select {
	case exit = <-done:
	default:
		select {
		case exit = <-done:
		case <-ctx.Done():
			// Prefer already published natural exit, without losing a late Wait result.
			select {
			case exit = <-done:
			default:
				r.StopReason = "canceled"
				if ctx.Err() == context.DeadlineExceeded {
					r.StopReason = "timeout"
				}
				if err := stop(); err != nil {
					r.SignalError = err.Error()
				}
				exit = <-done
			}
		}
	}
	r.Exited, r.ExitCode = exit.Exited, exit.Code
	if exit.Err != nil {
		r.WaitError = exit.Err.Error()
	}
}

func processAdmissionCancelled(ctx context.Context, r *processReceipt) bool {
	if ctx.Err() == nil {
		return false
	}
	r.Status = ToolFailed
	r.Error = "process canceled before spawn"
	r.StopReason = "canceled"
	if ctx.Err() == context.DeadlineExceeded {
		r.StopReason = "timeout"
	}
	return true
}
