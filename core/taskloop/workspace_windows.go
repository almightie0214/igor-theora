package taskloop

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/fileio"
)

// Git stats every ancestor when locking a ref.
func workspaceDir(home string) (string, error) {
	parent := filepath.Join(home, "theora-work")
	// Other users may stat the shared parent and create their own workspace.
	if err := fileio.CreateDirectory(parent, "(A;;0x84;;;AU)"); err != nil {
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
	dir := filepath.Join(parent, rand.Text())
	// Authenticated users may stat this directory, without listing it.
	return dir, fileio.CreateDirectory(dir, "(A;;0x80;;;AU)")
}
