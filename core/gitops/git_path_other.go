//go:build !windows

package gitops

import (
	"os/exec"
	"path/filepath"
)

func executablePath(name string) (string, error) { return exec.LookPath(name) }

func physicalPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}
