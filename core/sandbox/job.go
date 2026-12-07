package sandbox

import (
	"context"
	"os"
	"os/exec"
)

func runJob(ctx context.Context, cmd *exec.Cmd, input *os.File) error {
	if err := ctx.Err(); err != nil {
		return err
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
	err = cmd.Wait()
	close(exited)
	if !stop() {
		<-finished
		return ctx.Err()
	}
	return err
}

type progress struct {
	cpu        int64
	io, output uint64
}
