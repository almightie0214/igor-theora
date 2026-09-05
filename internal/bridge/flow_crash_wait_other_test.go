//go:build !unix && !windows

package bridge

import "os"

// Unsupported termination evidence must not silently pass the crash matrix.
func crashStateConfirmsKill(*os.ProcessState) bool {
	return false
}
