//go:build windows

package fileio

import (
	"errors"
	"os"
	"runtime"

	"golang.org/x/sys/windows"
)

func tryLockFile(lock *os.File) (bool, error) {
	var overlapped windows.Overlapped
	// Lock one byte at offset zero; FAIL_IMMEDIATELY | EXCLUSIVE_LOCK.
	err := windows.LockFileEx(
		windows.Handle(lock.Fd()),
		windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY,
		0, 1, 0, &overlapped,
	)
	runtime.KeepAlive(lock)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return false, nil
	}
	return false, os.NewSyscallError("LockFileEx", err)
}

func unlockFile(lock *os.File) error {
	var overlapped windows.Overlapped
	err := windows.UnlockFileEx(windows.Handle(lock.Fd()), 0, 1, 0, &overlapped)
	runtime.KeepAlive(lock)
	if err == nil {
		return nil
	}
	return os.NewSyscallError("UnlockFileEx", err)
}
