package maestro

import (
	"errors"
	"os"
	"syscall"
)

func commandWriteWasInterrupted(err error) bool {
	return errors.Is(err, os.ErrClosed) || errors.Is(err, syscall.ERROR_BROKEN_PIPE) ||
		errors.Is(err, syscall.ERROR_OPERATION_ABORTED)
}
