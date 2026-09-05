//go:build !windows

package maestro

import "syscall"

var bridgeProcessAttributes *syscall.SysProcAttr
