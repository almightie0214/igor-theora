//go:build !windows

package fileio

import (
	"errors"
	"os"
	"runtime"
	"syscall"
)

func tryLockFile(lock *os.File, exclusive bool) (bool, error) {
	flags := syscall.LOCK_SH
	if exclusive {
		flags = syscall.LOCK_EX
	}
	err := syscall.Flock(int(lock.Fd()), flags|syscall.LOCK_NB)
	runtime.KeepAlive(lock)
	// EAGAIN is the same errno as EWOULDBLOCK here.
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return false, nil
	}
	return err == nil, os.NewSyscallError("flock", err)
}

func unlockFile(lock *os.File) error {
	err := syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	runtime.KeepAlive(lock)
	return os.NewSyscallError("flock unlock", err)
}
