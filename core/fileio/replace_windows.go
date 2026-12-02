package fileio

import (
	"os"
	"time"

	"golang.org/x/sys/windows"
)

// Replace atomically publishes a closed, synced file on the same volume.
// When overwrite is false, an existing destination is left untouched.
func Replace(oldpath, newpath string, overwrite bool) error {
	old, err := windows.UTF16PtrFromString(oldpath)
	if err != nil {
		return err
	}
	next, err := windows.UTF16PtrFromString(newpath)
	if err != nil {
		return err
	}
	flags := uint32(windows.MOVEFILE_WRITE_THROUGH)
	if overwrite {
		flags |= windows.MOVEFILE_REPLACE_EXISTING
	}
	return retry(func() error {
		if err := windows.MoveFileEx(old, next, flags); err != nil {
			return &os.LinkError{Op: "replace", Old: oldpath, New: newpath, Err: err}
		}
		return nil
	}, time.Sleep, transientError)
}
