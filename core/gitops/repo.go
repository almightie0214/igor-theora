package gitops

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync"
)

func NotRepository(err error) bool {
	exit, ok := errors.AsType[*exec.ExitError](err)
	return ok && exit.ExitCode() == 128 && strings.HasPrefix(string(exit.Stderr), "fatal: not a git repository (or any")
}

// CommandError names the Git subcommand without logging its arguments.
// Of the global options we pass, -c and -C take a separate value.
func CommandError(args []string, err error, stderr []byte) error {
	name := "git"
	for i := 0; i < len(args); i++ {
		if args[i] == "-c" || args[i] == "-C" {
			i++
		} else if !strings.HasPrefix(args[i], "-") {
			name += " " + args[i]
			break
		}
	}
	if detail := strings.TrimSpace(string(stderr)); detail != "" {
		return fmt.Errorf("%s: %w: %s", name, err, detail)
	}
	return fmt.Errorf("%s: %w", name, err)
}

// LongPaths lets Git for Windows create and read refs and files past MAX_PATH.
// Git that Theora runs in its own folders writes project ref and file names
// deeper than the project holds them. Linux Git ignores the setting.
const LongPaths = "core.longpaths=true"

// The registry needs a single path spelling to identify each project.
func PhysicalPath(path string) (string, error) {
	return physicalPath(path)
}

var found struct {
	sync.Mutex
	path string
}

// Executable finds Git once per process. A failed lookup is not remembered,
// so Git installed while Theora runs is found on the next call.
func Executable() (string, error) {
	found.Lock()
	defer found.Unlock()
	if found.path == "" {
		path, err := executablePath()
		if err != nil {
			return "", err
		}
		found.path = path
	}
	return found.path, nil
}
