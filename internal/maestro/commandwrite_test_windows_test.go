package maestro

import "syscall"

func interruptedCommandErrorForTest() error {
	return syscall.ERROR_BROKEN_PIPE
}
