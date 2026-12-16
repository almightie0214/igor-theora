package theora

import (
	"os/exec"
	"path/filepath"
)

func revealCommand(path string) *exec.Cmd {
	return exec.Command("xdg-open", filepath.Dir(path))
}

func detachUserProgram(*exec.Cmd) {}
