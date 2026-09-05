//go:build !unix && !windows

package maestro

import "os"

func interruptedCommandErrorForTest() error {
	return os.ErrClosed
}
