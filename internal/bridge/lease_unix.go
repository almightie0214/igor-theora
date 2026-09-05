//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris

package bridge

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

var errLockContended = errors.New("runtime lock is held")

func tryLockFile(file *os.File) error {
	err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN) {
		return errLockContended
	}
	return err
}

func unlockFile(file *os.File) error {
	return unix.Flock(int(file.Fd()), unix.LOCK_UN)
}
