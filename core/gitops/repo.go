package gitops

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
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

// UploadPack is the fetch option for a local source. Git starts the source's
// upload-pack without this command's -c settings, so it needs its own long
// paths to read the source's refs and objects past MAX_PATH. exe is the Git
// that serves; config adds more settings for it.
func UploadPack(exe string, config ...string) string {
	opt := "--upload-pack='" + strings.ReplaceAll(exe, "'", `'\''`) + "' -c " + LongPaths
	for _, c := range config {
		opt += " -c " + c
	}
	return opt + " upload-pack"
}

// EmptyTree names the empty tree in the object format of oid.
func EmptyTree(oid string) string {
	if len(oid) == 64 {
		return "6ef19b41225c5369f1c104d45d8d85efa9b057b53b14b4b9b939dd74decc5321"
	}
	return "4b825dc642cb6eb9a060e54bf8d69288fbee4904"
}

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

var alternateQuote = strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "\n", "\\n", "\r", "\\r", "\t", "\\t")

// PackFrom readies cmd, a `pack-objects --revs <objects>/pack/pack` run, to
// write every object revs (rev-list arguments, "--not" allowed) name into one
// pack of the store objects, reading them also from the store source. The
// source is an alternate of this one process only: no transport runs, and
// the destination shares no objects with the source afterwards.
func PackFrom(cmd *exec.Cmd, objects, source string, revs ...string) {
	cmd.Env = append(slices.Clip(cmd.Env), "GIT_OBJECT_DIRECTORY="+objects,
		`GIT_ALTERNATE_OBJECT_DIRECTORIES="`+alternateQuote.Replace(filepath.ToSlash(source))+`"`)
	cmd.Stdin = strings.NewReader(strings.Join(revs, "\n") + "\n")
}
