package conversation

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/gitops"
)

// hookLine runs a plugin hook in Git Bash, as Claude Code does on Windows: plugin hooks are bash.
// The hook text travels in the environment so cmd.exe, which starts the worker command, never parses it.
func hookLine(line string, env map[string]string) (string, error) {
	git, err := gitops.Executable()
	if err != nil {
		return "", err
	}
	for dir := filepath.Dir(git); ; {
		bash := filepath.Join(dir, "bin", "bash.exe")
		if info, err := os.Stat(bash); err == nil && !info.IsDir() {
			env["THEORA_HOOK"] = line
			return `"` + bash + `" -c "eval \"$THEORA_HOOK\""`, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("Git Bash(bin\\bash.exe)를 찾지 못함: " + git)
		}
		dir = parent
	}
}
