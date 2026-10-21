//go:build !windows

package main

import (
	"errors"
	"syscall"
)

// processAlive reports whether pid still runs. EPERM means the process exists
// but belongs to another user, which is still a live holder.
func processAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}
