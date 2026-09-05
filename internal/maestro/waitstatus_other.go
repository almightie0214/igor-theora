//go:build !unix && !windows

package maestro

// Non-Unix ProcessState does not prove whether Kill caused the observed exit.
func waitConfirmsForceKill(_ *childRecord) bool {
	return false
}
