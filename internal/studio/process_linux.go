//go:build linux && amd64

package studio

import (
	"os/exec"
	"syscall"
)

func executeProcess(c processRequest, r *processReceipt) {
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
	_ = cmd.Wait()
	if cmd.ProcessState != nil {
		r.Exited = cmd.ProcessState.Exited()
		r.ExitCode = cmd.ProcessState.ExitCode()
	}
	p.finish(r)
}
