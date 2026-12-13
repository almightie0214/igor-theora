package fileio

import (
	"os"
	"os/user"
	"path/filepath"
)

// The name is stable across consoles. A sandbox covering the temp directory
// must bind the denial before any other worker puts a home there.
func SandboxStateParent() (string, error) {
	account, err := user.Current()
	if err != nil {
		return "", err
	}
	base, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "theora-sandbox-state-"+account.Uid), nil
}
