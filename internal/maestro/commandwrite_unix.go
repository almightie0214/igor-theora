//go:build unix

package maestro

import (
	"errors"
	"os"
	"syscall"
)

func commandWriteWasInterrupted(err error) bool {
	return errors.Is(err, os.ErrClosed) || errors.Is(err, syscall.EPIPE)
}
