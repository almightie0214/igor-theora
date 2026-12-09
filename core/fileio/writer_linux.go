package fileio

import (
	"errors"
	"golang.org/x/sys/unix"
)

func writerGone(pid int) (bool, error) {
	err := unix.Kill(pid, 0)
	if errors.Is(err, unix.ESRCH) {
		return true, nil
	}
	if errors.Is(err, unix.EPERM) {
		return false, nil
	}
	return false, err
}
