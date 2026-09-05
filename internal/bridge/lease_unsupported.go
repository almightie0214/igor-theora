//go:build !windows && !darwin && !dragonfly && !freebsd && !linux && !netbsd && !openbsd && !solaris

package bridge

import (
	"errors"
	"os"
)

var errLockContended = errors.New("runtime lock is held")
var errLockUnsupported = errors.New("runtime file locking is not supported on this platform")

func tryLockFile(_ *os.File) error {
	return errLockUnsupported
}

func unlockFile(_ *os.File) error {
	return nil
}
