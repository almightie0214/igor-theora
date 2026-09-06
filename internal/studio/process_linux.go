//go:build linux && amd64

package studio

import (
	"context"
	"os/exec"
	"syscall"
)

func executeProcess(ctx context.Context, c processRequest, r *processReceipt) {
	p, err := newProcessPipes(r)
	if err != nil {
		r.Status = ToolFailed
		r.Error = "stdio allocation failed"
		return
	}
	defer p.close()
	cmd := exec.Command(c.Executable, c.Args...)
	cmd.Dir = r.Workspace
	cmd.Env = []string{}
	cmd.Stdin = p.input
	cmd.Stdout = p.output
	cmd.Stderr = p.diagnostic
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err = cmd.Start(); err != nil {
		r.Status = ToolFailed
		r.Error = "process spawn failed"
		return
	}
	r.PID = cmd.Process.Pid
	p.drain(r)
	settleProcess(ctx, r, func() processExit {
		err := cmd.Wait()
		exit := processExit{Err: err}
		if cmd.ProcessState != nil {
			exit.Exited = cmd.ProcessState.Exited() || cmd.ProcessState.Sys().(syscall.WaitStatus).Signaled()
			exit.Code = cmd.ProcessState.ExitCode()
		}
		return exit
	}, cmd.Process.Kill)
	p.finish(r)
}
