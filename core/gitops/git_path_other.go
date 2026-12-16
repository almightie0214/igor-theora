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
