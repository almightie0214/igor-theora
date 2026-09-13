//go:build !windows && !darwin && !dragonfly && !freebsd && !linux && !netbsd && !openbsd && !solaris

package maestro

import (
	"os"
	"os/exec"
	"syscall"
)

var bridgeProcessAttributes *syscall.SysProcAttr

func inheritAPISession(command *exec.Cmd, channel *os.File) uintptr {
	handle := uintptr(3 + len(command.ExtraFiles))
	command.ExtraFiles = append(command.ExtraFiles, channel)
	return handle
}
