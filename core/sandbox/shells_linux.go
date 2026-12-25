package sandbox

import (
	"cmp"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// Shells lists the shells /etc/shells names, the person's own first and each name once.
func Shells() []Shell {
	data, _ := os.ReadFile("/etc/shells") // a small system can lack it
	var shells []Shell
	for _, line := range append([]string{cmp.Or(os.Getenv("SHELL"), "/bin/sh")}, strings.Split(string(data), "\n")...) {
		found, err := exec.LookPath(strings.TrimSpace(line))
		if err != nil || !filepath.IsAbs(found) || slices.ContainsFunc(shells, func(s Shell) bool { return filepath.Base(s.path) == filepath.Base(found) }) {
			continue
		}
		shell := Shell{ID: found, path: found}
		if filepath.Base(found) == "bash" {
			shell.env = bashMarks
		}
		shells = append(shells, shell)
	}
	return shells
}
