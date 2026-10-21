//go:build !windows

package codex

import (
	"errors"
	"os"
	"runtime"
	"syscall"
)

// tryLockFile reports whether this process holds the file's exclusive lock.
func tryLockFile(lock *os.File) (bool, error) {
	err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	runtime.KeepAlive(lock)
	if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
		return false, nil
	}
	return err == nil, os.NewSyscallError("flock", err)
}

func unlockFile(lock *os.File) error {
	err := syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	runtime.KeepAlive(lock)
	return os.NewSyscallError("flock unlock", err)
}
