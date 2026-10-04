//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris

package maestro

import (
	"github.com/almightie0214/igor-theora/internal/nativeprocess"
	"os"
	"syscall"
)

// Keep the pipe-controlled Bridge out of Maestro's foreground process group.
// This changes signal delivery only; stop/kill/Wait still target the exact child.
var bridgeProcessAttributes = &syscall.SysProcAttr{Setpgid: true}

func inheritAPISession(command *nativeprocess.Cmd, channel *os.File) uintptr {
	handle := uintptr(3 + len(command.ExtraFiles))
	command.ExtraFiles = append(command.ExtraFiles, channel)
	return handle
}
