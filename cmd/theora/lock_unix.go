//go:build !windows

package main

import (
	"errors"
	"syscall"
)

// EPERM still means a live holder: the process exists but belongs to another user.
func processAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}
