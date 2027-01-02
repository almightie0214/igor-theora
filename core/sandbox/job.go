package sandbox

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"sync/atomic"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
)

type runningJob struct {
	processGroup
	wait    func() (int, error)
	pid     int
	streams *jobStreams
}

type exitStatus int

func (s exitStatus) Error() string { return fmt.Sprintf("exit status %d", int(s)) }

func (j *runningJob) waitSuccess() error {
	exit, err := j.wait()
	if err == nil && exit != 0 {
		return exitStatus(exit)
	}
	return err
}

// Programs must transfer bytes. Worker startup and permission cleanup can
// also make progress through Windows security descriptor operations.
type progress struct{ io, output, otherOps, otherBytes uint64 }

type activity struct {
	bytes bool // only these count
	last  progress
	since time.Time
	limit time.Duration
}

func (a *activity) stalled(job processGroup, output uint64) (bool, error) {
	now, err := job.sample(output)
	if err != nil {
		return false, fmt.Errorf("job accounting: %w", err)
	}
	if a.bytes {
		// A path lookup loop can increase OtherOperationCount indefinitely, and so
		// do the timers of a program that hangs.
		now.otherOps = 0
	}
	if now != a.last {
		a.last = now
		a.since = time.Now()
	}
	return time.Since(a.since) >= a.limit, nil
}

func (a *activity) interval() time.Duration {
	return max(time.Millisecond, min(time.Second, a.limit/4))
}

type countedStream struct {
	dest  io.Writer
	bytes *atomic.Uint64
}

func (s countedStream) Write(p []byte) (int, error) {
	n, err := s.dest.Write(p)
	s.bytes.Add(uint64(n))
	return n, err
}

type jobExit struct {
	done chan struct{}
	err  error
}

func (j *runningJob) exit() *jobExit {
	exited := &jobExit{done: make(chan struct{})}
	go func() { exited.err = j.waitSuccess(); close(exited.done) }()
	return exited
}

// Watch only the operation holding up startup or teardown. Between them
// an idle worker or a quiet background command may run indefinitely.
func (j *runningJob) watch(ctx context.Context, exited *jobExit, ready <-chan struct{}, limit time.Duration, out *atomic.Uint64, operation error) error {
	a := activity{since: time.Now(), limit: cmp.Or(limit, DefaultStall)}
	tick := time.NewTicker(a.interval())
	defer tick.Stop()
	for {
		select {
		case <-exited.done:
			return nil
		case <-ready:
			return nil
		case <-ctx.Done():
			return errors.Join(ctx.Err(), j.kill(a.limit))
		case <-tick.C:
			stalled, err := a.stalled(j.processGroup, out.Load())
			if !stalled && err == nil {
				continue
			}
			select {
			case <-exited.done:
				return nil
			case <-ready:
				return nil
			default:
			}
			if stalled {
				err = lang.Errorf("%s 동안 출력·입출력 진전 없음", a.limit)
			}
			return errors.Join(fmt.Errorf("%w (PID %d): %w", operation, j.pid, err), j.kill(a.limit))
		}
	}
}

func (w *Worker) runJob(ctx context.Context, cmd *exec.Cmd, init request, reader io.Closer) error {
	if ctx.Err() != nil {
		return nil
	}
	job, err := startJob(cmd, true)
	if err != nil {
		return err
	}
	defer job.close()
	exited := job.exit()
	name := lang.Errorf("대화 워커")
	if init.Op == "init" {
		name = errors.New("theora-srt")
	}
	place := lang.Errorf("%w · 작업 폴더 %s · 상태 %s", name, init.Dir, init.Folders.State)
	err = job.watch(ctx, exited, w.ready, init.Stall, &w.transferred, lang.Errorf("%w 시작", place))
	if err == nil {
		select {
		case <-exited.done:
			if ctx.Err() != nil {
				return nil
			}
			return exited.err
		case <-ctx.Done():
			w.BeginClose()
			w.input.Close()
		case <-w.closing:
		}
		err = job.watch(context.Background(), exited, nil, init.Stall, &w.transferred, lang.Errorf("%w 종료", place))
		if err == nil {
			if ctx.Err() != nil {
				return nil
			}
			return exited.err
		}
	}
	// Unblock the handshake and any final reads even if a killed process
	// remains in an uninterruptible system call. Its streams still belong to Wait.
	w.abortErr = err
	close(w.aborted)
	reader.Close()
	w.input.Close()
	<-exited.done
	return err
}
