package taskloop

import (
	"crypto/rand"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/fileio"
)

func workspaceDir(home string) (string, error) {
	parent := filepath.Join(home, "theora-work")
	if err := fileio.EnsureWorkspaceParent(parent); err != nil {
		return "", err
	}
	// Record the name under the Task lock before creating this directory.
	return filepath.Join(parent, rand.Text()), nil
}
