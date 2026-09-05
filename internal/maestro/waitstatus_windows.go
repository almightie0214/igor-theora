package maestro

// os.Process.Kill uses TerminateProcess with status 1 on Windows.
func waitConfirmsForceKill(child *childRecord) bool {
	state := child.command.ProcessState
	return state != nil && state.ExitCode() == 1
}
