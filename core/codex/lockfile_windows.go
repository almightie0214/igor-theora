//go:build windows

package codex

import (
	"errors"
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

// tryLockFile reports whether this process holds the file's exclusive lock.
func tryLockFile(lock *os.File) (acquired bool, err error) {
	dll := syscall.NewLazyDLL("kernel32.dll")
	if err := dll.Load(); err != nil {
		return false, err
	}
	defer func() { err = errors.Join(err, syscall.FreeLibrary(syscall.Handle(dll.Handle()))) }()
	var overlapped syscall.Overlapped
	// Lock one byte at offset zero; FAIL_IMMEDIATELY | EXCLUSIVE_LOCK.
	proc := dll.NewProc("LockFileEx")
	result, _, err := proc.Call(lock.Fd(), 3, 0, 1, 0, uintptr(unsafe.Pointer(&overlapped)))
	runtime.KeepAlive(lock)
	if result != 0 {
		return true, nil
	}
	if errors.Is(err, syscall.Errno(33)) { // ERROR_LOCK_VIOLATION
		return false, nil
	}
	return false, os.NewSyscallError("LockFileEx", err)
}

func unlockFile(lock *os.File) (err error) {
	dll := syscall.NewLazyDLL("kernel32.dll")
	if err := dll.Load(); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, syscall.FreeLibrary(syscall.Handle(dll.Handle()))) }()
	var overlapped syscall.Overlapped
	proc := dll.NewProc("UnlockFileEx")
	result, _, err := proc.Call(lock.Fd(), 0, 1, 0, uintptr(unsafe.Pointer(&overlapped)))
	runtime.KeepAlive(lock)
	if result != 0 {
		return nil
	}
	return os.NewSyscallError("UnlockFileEx", err)
}
