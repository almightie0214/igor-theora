package sandbox

import (
	"context"
	"fmt"
	"os"
	"os/exec"
)

type runningJob struct {
	processGroup
	wait func() (int, error)
}

func (j *runningJob) waitSuccess() error {
	exit, err := j.wait()
	if err == nil && exit != 0 {
		return fmt.Errorf("exit status %d", exit)
	}
	return err
}

// runJob reports how the worker failed. ctx is its lifetime: once the owner ends
// it, the worker's exit is no failure, and a start it prevents is the starter's to report.
func runJob(ctx context.Context, cmd *exec.Cmd, input *os.File) error {
	if ctx.Err() != nil {
		return nil
	}
	job, err := startJob(cmd)
	if err != nil {
		return err
	}
	defer job.close()
	// Join the cancellation callback before releasing its handle.
	finished := make(chan struct{})
	exited := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { job.stopWorker(input, exited, cmd.WaitDelay); close(finished) })
	err = job.waitSuccess()
	close(exited)
	if !stop() {
		<-finished
		return nil
	}
	return err
}

// progress counts only bytes moved: output, reads and writes. CPU time is not
// progress, or a loop that retries a refused call would never stall.
type progress struct{ io, output uint64 }
