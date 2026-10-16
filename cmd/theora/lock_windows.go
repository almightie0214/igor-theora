//go:build windows

package main

import (
	"errors"
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

const (
	processQueryLimitedInformation = 0x1000
	stillActive                    = 259
)

// processAlive reports whether pid still runs. An access-denied open means
// the process exists but cannot be inspected, which is still a live holder.
func processAlive(pid int) bool {
	handle, err := syscall.OpenProcess(processQueryLimitedInformation, false, uint32(pid))
	if err != nil {
		return errors.Is(err, syscall.ERROR_ACCESS_DENIED)
	}
	defer syscall.CloseHandle(handle)
	var code uint32
	return syscall.GetExitCodeProcess(handle, &code) == nil && code == stillActive
}

func tryExecutionControlLock(lock *os.File) (acquired bool, err error) {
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

func unlockExecutionControl(lock *os.File) (err error) {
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
