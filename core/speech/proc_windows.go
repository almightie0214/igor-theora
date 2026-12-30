package speech

import (
	"os/exec"
	"syscall"
)

func hideProcess(cmd *exec.Cmd)       { cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000} }
func stopProcess(cmd *exec.Cmd) error { return cmd.Process.Kill() }
