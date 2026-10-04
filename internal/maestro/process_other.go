//go:build !windows && !darwin && !dragonfly && !freebsd && !linux && !netbsd && !openbsd && !solaris

package maestro

import (
	"github.com/almightie0214/igor-theora/internal/nativeprocess"
	"os"
	"syscall"
)

var bridgeProcessAttributes *syscall.SysProcAttr

func inheritAPISession(command *nativeprocess.Cmd, channel *os.File) uintptr {
	handle := uintptr(3 + len(command.ExtraFiles))
	command.ExtraFiles = append(command.ExtraFiles, channel)
	return handle
}
