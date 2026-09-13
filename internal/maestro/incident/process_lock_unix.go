//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package incident

import (
	"os"
	"syscall"
)

func lockProcessStore(file *os.File) error {
	return syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
}
