package sandbox

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"time"
)

type runningJob struct {
	processGroup
	wait func() (int, error)
	pid  int
}

func (j *runningJob) waitSuccess() error {
	exit, err := j.wait()
	if err == nil && exit != 0 {
		return fmt.Errorf("exit status %d", exit)
	}
	return err
}

// EOF lets the worker end command groups and the launcher revoke grants.
// Only force the job if shutdown itself stops making progress.
const shutdownGrace = 10 * time.Second

func (w *Worker) runJob(ctx context.Context, cmd *exec.Cmd) error {
	if ctx.Err() != nil {
		return nil
	}
	job, err := startJob(cmd)
	if err != nil {
		return err
	}
	w.pid.Store(int64(job.pid))
	defer job.close()
	exited := make(chan error, 1)
	go func() { exited <- job.waitSuccess() }()
	select {
	case err := <-exited:
		if ctx.Err() != nil {
			return nil
		}
		return err
	case <-ctx.Done():
		w.input.Close()
	}
	select {
	case <-exited:
		return nil
	case <-time.After(shutdownGrace):
		err = errors.Join(fmt.Errorf("워커가 끝나지 않아 강제 종료함 (PID %d)", job.pid), job.kill())
	}
	// The wait owns the diagnostic streams. Only read those after it returns.
	<-exited
	return err
}

// progress counts only bytes moved: output, reads and writes. CPU time is not
// progress, or a loop that retries a refused call would never stall.
type progress struct{ io, output uint64 }
