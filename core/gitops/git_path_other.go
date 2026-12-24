//go:build !windows

package gitops

import (
	"os/exec"
	"path/filepath"
)

func hideWindow(*exec.Cmd) {}

func executablePath() (string, error) { return exec.LookPath("git") }

func physicalPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

// diskPath gives the name that the disk has for a path, and whether that is the only one. A folder that the person has
// mounted a second time elsewhere is not told apart.
func diskPath(path string) (string, bool) { return path, true }
