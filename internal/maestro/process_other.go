//go:build !windows && !darwin && !dragonfly && !freebsd && !linux && !netbsd && !openbsd && !solaris

package maestro

import (
	"os"
	"os/exec"
	"syscall"
)

var bridgeProcessAttributes *syscall.SysProcAttr

func inheritAPISession(command *exec.Cmd, channel *os.File) uintptr {
	command.ExtraFiles = []*os.File{channel}
	return 3
}
