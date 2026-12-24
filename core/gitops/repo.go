package gitops

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/almightie0214/igor-theora/core/lang"
)

func NotRepository(err error) bool {
	exit, ok := errors.AsType[*exec.ExitError](err)
	return ok && exit.ExitCode() == 128 && strings.HasPrefix(string(exit.Stderr), "fatal: not a git repository (or any")
}

// HasGit tells whether a folder is the top of a checkout: it holds a Git folder, or a file that links to one.
func HasGit(dir string) (bool, error) {
	_, err := os.Lstat(filepath.Join(dir, ".git"))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// subcommand finds the Git command in arguments. Of the global options we pass,
// -c and -C take a separate value.
func subcommand(args []string) string {
	for i := 0; i < len(args); i++ {
		if args[i] == "-c" || args[i] == "-C" {
			i++
		} else if !strings.HasPrefix(args[i], "-") {
			return args[i]
		}
	}
	return ""
}

// CommandError names the Git subcommand without logging its arguments.
func CommandError(args []string, err error, stderr []byte) error {
	name := strings.TrimSpace("git " + subcommand(args))
	if detail := strings.TrimSpace(string(stderr)); strings.Contains(detail, "detected dubious ownership") {
		trust := detail[strings.LastIndexByte(detail, '\n')+1:] // Git ends with the command that lets it.
		return lang.Errorf("Git이 이 저장소를 열지 않았습니다. 저장소를 만든 계정이 지금 사용자가 아닙니다. 격리된 셸에서 모델이 만든 저장소도 그렇습니다. 저장소 설정(.git/config)과 훅은 프로그램을 실행할 수 있으니 먼저 살펴보고, 믿을 수 있으면 터미널에서 실행하세요: %s", strings.TrimSpace(trust))
	} else if detail != "" {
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
	return otherSide("upload-pack", exe, config...)
}

func otherSide(name, exe string, config ...string) string {
	opt := "--" + name + "='" + strings.ReplaceAll(exe, "'", `'\''`) + "' -c " + LongPaths
	for _, c := range config {
		opt += " -c " + c
	}
	return opt + " " + name
}

// EmptyTree256 names the empty tree in a repository whose object format is SHA-256.
const EmptyTree256 = "6ef19b41225c5369f1c104d45d8d85efa9b057b53b14b4b9b939dd74decc5321"

// EmptyTree names the empty tree in the object format of oid.
func EmptyTree(oid string) string {
	if len(oid) == 64 {
		return EmptyTree256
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

// Alternate names an object store in a list of those that a repository borrows from.
func Alternate(path string) string {
	return `"` + alternateQuote.Replace(filepath.ToSlash(path)) + `"`
}

// PackFrom readies cmd, a `pack-objects --revs <objects>/pack/pack` run, to
// write every object revs (rev-list arguments, "--not" allowed) name into one
// pack of the store objects, reading them also from the store source. The
// source is an alternate of this one process only: no transport runs, and
// the destination shares no objects with the source afterwards.
func PackFrom(cmd *exec.Cmd, objects, source string, revs ...string) {
	cmd.Env = append(slices.Clip(cmd.Env), "GIT_OBJECT_DIRECTORY="+objects,
		"GIT_ALTERNATE_OBJECT_DIRECTORIES="+Alternate(source))
	cmd.Stdin = strings.NewReader(strings.Join(revs, "\n") + "\n")
}
