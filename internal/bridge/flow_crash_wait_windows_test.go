package bridge

import "os"

// Go's successful Process.Kill uses TerminateProcess with exit code 1.
// The caller also requires a successful kill request and an ExitError from Wait.
func crashStateConfirmsKill(state *os.ProcessState) bool {
	return state.ExitCode() == 1
}
