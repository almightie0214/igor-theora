//go:build !windows && !darwin && !dragonfly && !freebsd && !linux && !netbsd && !openbsd && !solaris

package maestro

import "syscall"

var bridgeProcessAttributes *syscall.SysProcAttr
