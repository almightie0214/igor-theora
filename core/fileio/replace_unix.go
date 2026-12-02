//go:build !windows

package fileio

import (
	"errors"
	"os"
	"path/filepath"
)

// Replace atomically publishes a closed, synced file on the same filesystem.
// When overwrite is false, an existing destination is left untouched.
func Replace(oldpath, newpath string, overwrite bool) error {
	if overwrite {
		if err := Rename(oldpath, newpath); err != nil {
			return err
		}
	} else {
		if err := os.Link(oldpath, newpath); err != nil {
			return err
		}
		if err := os.Remove(oldpath); err != nil {
			return err
		}
	}
	// Syncing the file alone does not make its newly published name durable.
	dir, err := os.Open(filepath.Dir(newpath))
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}
