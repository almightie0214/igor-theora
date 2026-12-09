//go:build windows

package fileio

import (
	"errors"
	"os"
	"runtime"

	"golang.org/x/sys/windows"
)

func tryLockFile(lock *os.File, exclusive bool) (bool, error) {
	var overlapped windows.Overlapped
	flags := uint32(windows.LOCKFILE_FAIL_IMMEDIATELY)
	if exclusive {
		flags |= windows.LOCKFILE_EXCLUSIVE_LOCK
	}
	err := windows.LockFileEx(
		windows.Handle(lock.Fd()),
		flags,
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
