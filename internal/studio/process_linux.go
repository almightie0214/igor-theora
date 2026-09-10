//go:build linux && amd64

package studio

import (
	"context"
	"os/exec"
	"syscall"

	"golang.org/x/sys/unix"
)

func processEnvironment() ([]string, error) { return []string{}, nil }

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
	cmd.Env = append([]string{}, r.Environment...)
	cmd.Stdin = p.input
	cmd.Stdout = p.output
	cmd.Stderr = p.diagnostic
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if processAdmissionCancelled(ctx, r) {
		return
	}
	if err = cmd.Start(); err != nil {
		r.Status = ToolFailed
		r.Error = "process spawn failed"
		return
	}
	r.Activated = true
	r.PID = cmd.Process.Pid
	p.drain(r)
	settleProcessGroup(ctx, r, func() (bool, error) {
		var info unix.Siginfo
		err := unix.Waitid(unix.P_PID, r.PID, &info, unix.WEXITED|unix.WNOWAIT|unix.WNOHANG, nil)
		if err == unix.EINTR {
			return false, nil
		}
		return info.Signo != 0, err
	}, func() error { return syscall.Kill(-r.PID, syscall.SIGKILL) }, func() processExit {
		err := cmd.Wait()
		exit := processExit{Err: err}
		if cmd.ProcessState != nil {
			exit.Exited = cmd.ProcessState.Exited() || cmd.ProcessState.Sys().(syscall.WaitStatus).Signaled()
			exit.Code = cmd.ProcessState.ExitCode()
		}
		return exit
	})
	p.finish(r)
}
