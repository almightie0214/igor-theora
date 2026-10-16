//go:build !windows

package main

import (
	"errors"
	"os"
	"runtime"
	"syscall"
)

// processAlive reports whether pid still runs. EPERM means the process exists
// but belongs to another user, which is still a live holder.
func processAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func tryExecutionControlLock(lock *os.File) (bool, error) {
	err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	runtime.KeepAlive(lock)
	if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
		return false, nil
	}
	return err == nil, os.NewSyscallError("flock", err)
}

func unlockExecutionControl(lock *os.File) error {
	err := syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	runtime.KeepAlive(lock)
	return os.NewSyscallError("flock unlock", err)
}
