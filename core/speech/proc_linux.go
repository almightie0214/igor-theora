package speech

import (
	"os/exec"
	"syscall"
)

func hideProcess(*exec.Cmd)           {}
func stopProcess(cmd *exec.Cmd) error { return cmd.Process.Signal(syscall.SIGTERM) }
