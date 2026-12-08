package testdir

import (
	"errors"
	"golang.org/x/sys/unix"
	"os"
)

// readOnlyFilesystem identifies read-only mounts as unsuitable for test homes.
func readOnlyFilesystem(err error) bool { return errors.Is(err, unix.EROFS) }

// profileTemp returns the user's temporary directory on Linux.
func profileTemp() (string, error) { return os.TempDir(), nil }
