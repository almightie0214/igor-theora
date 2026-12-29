package fileio

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/lang"
)

// Remote tells that a path which a folder's file names leads to another computer than the folder is on.
func Remote(folder, path string) bool {
	volume := func(path string) string { return filepath.VolumeName(filepath.FromSlash(path)) }
	return len(volume(path)) > 2 && !strings.EqualFold(volume(path), volume(folder))
}

// EnsurePrivateDirectory preserves the DACL of an existing directory.
func EnsurePrivateDirectory(dir string) error {
	return ensurePrivateDirectory(dir, false)
}

// EnsureWorkspaceParent also lets sandboxed build tools list the new directory.
func EnsureWorkspaceParent(dir string) error {
	return ensurePrivateDirectory(dir, true)
}

// CreateWorkspaceDirectory requires a fresh directory even after a restart.
func CreateWorkspaceDirectory(dir string) error {
	return createPrivateDirectory(dir, true)
}

func ensurePrivateDirectory(dir string, workspace bool) error {
	if err := os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
		return err
	}
	err := createPrivateDirectory(dir, workspace)
	if !errors.Is(err, os.ErrExist) {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if info.Mode().Type() != os.ModeDir {
		return lang.Errorf("expected directory: %s", dir)
	}
	return nil
}
