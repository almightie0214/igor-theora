//go:build unix

package maestro

import (
	"syscall"
)

func waitConfirmsForceKill(child *childRecord) bool {
	state := child.command.ProcessState
	if state == nil {
		return false
	}
	status, ok := state.Sys().(syscall.WaitStatus)
	return ok && status.Signaled() && status.Signal() == syscall.SIGKILL
}
