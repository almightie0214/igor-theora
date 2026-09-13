//go:build !windows && !darwin && !dragonfly && !freebsd && !linux && !netbsd && !openbsd

package incident

import (
	"errors"
	"os"
)

func lockProcessStore(*os.File) error {
	return errors.New("Maestro incident process lease is unsupported on this platform")
}
