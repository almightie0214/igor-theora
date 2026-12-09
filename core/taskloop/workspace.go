package taskloop

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

func workspaceDir(home string) (string, error) {
	parent := filepath.Join(home, "theora-work")
	if err := createWorkspaceDirectory(parent, true); err != nil {
		if !errors.Is(err, os.ErrExist) {
			return "", err
		}
		info, err := os.Lstat(parent)
		if err != nil {
			return "", err
		}
		if info.Mode().Type() != os.ModeDir {
			return "", fmt.Errorf("workspace parent %s must be a directory", parent)
		}
	}
	// Record the name under the Task lock before creating this directory.
	return filepath.Join(parent, rand.Text()), nil
}
