//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris

package maestro

import "syscall"

// Keep the pipe-controlled Bridge out of Maestro's foreground process group.
// This changes signal delivery only; stop/kill/Wait still target the exact child.
var bridgeProcessAttributes = &syscall.SysProcAttr{Setpgid: true}
