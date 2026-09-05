//go:build !unix && !windows

package maestro

import (
	"errors"
	"os"
)

func commandWriteWasInterrupted(err error) bool {
	return errors.Is(err, os.ErrClosed)
}
