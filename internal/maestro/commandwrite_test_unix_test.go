//go:build unix

package maestro

import "syscall"

func interruptedCommandErrorForTest() error {
	return syscall.EPIPE
}
