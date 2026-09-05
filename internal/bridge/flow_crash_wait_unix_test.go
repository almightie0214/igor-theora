//go:build unix

package bridge

import (
	"os"
	"syscall"
)

func crashStateConfirmsKill(state *os.ProcessState) bool {
	status, ok := state.Sys().(syscall.WaitStatus)
	return ok && status.Signaled() && status.Signal() == syscall.SIGKILL
}
