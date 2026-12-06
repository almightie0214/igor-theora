package fileio

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// EnsurePrivateDirectory preserves the DACL of an existing directory.
func EnsurePrivateDirectory(dir string) error {
	if err := os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
		return err
	}
	err := createPrivateDirectory(dir)
	if !errors.Is(err, os.ErrExist) {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if info.Mode().Type() != os.ModeDir {
		return fmt.Errorf("expected directory: %s", dir)
	}
	return nil
}
