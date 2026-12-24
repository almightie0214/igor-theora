package sandbox

import (
	"context"
	"errors"
	"os/exec"
	"sync/atomic"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
)

// ErrStalled ends a program that reads and writes nothing for too long.
var ErrStalled = lang.Errorf("입출력 진전 없음")

type ManagedExit struct{ Err, Cleanup error }

// StartManaged runs a host program, not an srt worker. Use the same atomic
// process-group/job membership for every child, including stdio bridges.
// The returned channel closes only after the entire tree has been stopped.
func StartManaged(ctx context.Context, cmd *exec.Cmd, stall time.Duration, busy *atomic.Bool) (<-chan ManagedExit, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	j, err := startJob(cmd, true)
	if err != nil {
		return nil, err
	}
	done := make(chan ManagedExit, 1)
	go func() {
		defer close(done)
		exit := j.exit()
		a := activity{since: time.Now(), limit: stall}
		tick := time.NewTicker(a.interval())
		defer tick.Stop()
		var cause error
	loop:
		for {
			select {
			case <-exit.done:
				cause = exit.err
				break loop
			case <-ctx.Done():
				cause = ctx.Err()
				break loop
			case <-tick.C:
				if busy != nil && busy.Load() {
					a.since = time.Now()
					continue
				}
				stuck, err := a.stalled(j.processGroup, 0)
				if err != nil {
					cause = err
					break loop
				}
				if stuck {
					cause = ErrStalled
					break loop
				}
			}
		}
		cleanup := j.kill(stall)
		<-exit.done
		done <- ManagedExit{cause, errors.Join(cleanup, j.close())}
	}()
	return done, nil
}
