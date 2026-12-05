package gitops

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
)

const outputLimit = 1 << 20

type Repo struct {
	executable string
	lock       repoLock
}

// The registry needs a single path spelling to identify each project.
func PhysicalPath(path string) (string, error) {
	return physicalPath(path)
}

func gitExecutable() (string, error) { return Executable() }

// Executable defaults to Git so existing Git callers share the same lookup boundary.
func Executable(names ...string) (string, error) {
	name := "git"
	if len(names) > 0 {
		name = names[0]
	}
	return executablePath(name, installedGitPaths)
}

func executablePath(name string, paths func() []string) (string, error) {
	path, err := exec.LookPath(name)
	if errors.Is(err, exec.ErrNotFound) {
		if refreshErr := refreshPath(paths()); refreshErr != nil {
			return "", errors.Join(err, refreshErr)
		}
		path, err = exec.LookPath(name)
	}
	if err != nil {
		guide := "Git을 설치하세요.\n\nwinget install --id Git.Git -e --source winget\n\nhttps://git-scm.com/download/win\n\n설치가 끝나면 자동으로 시작합니다. 확인: 지금 다시 확인, 취소: 시작 중단."
		if name == "gh" {
			guide = "GitHub CLI(gh)를 설치하고 로그인하세요.\n\nwinget install --id GitHub.cli -e --source winget\n\ngh auth login"
		}
		return "", fmt.Errorf("%s\nfind %s executable: %w", lang.Text(lang.Current(), guide), name, err)
	}
	if name == "git" {
		path = directGitPath(path)
	}
	return path, nil
}

func refreshPath(values []string) error {
	current := os.Getenv("PATH")
	dirs := filepath.SplitList(current)
	for _, value := range values {
		for _, dir := range filepath.SplitList(value) {
			if dir == "" || pathListed(dirs, dir) {
				continue
			}
			dirs = append(dirs, dir)
			if current != "" {
				current += string(os.PathListSeparator)
			}
			current += dir
		}
	}
	if current == os.Getenv("PATH") {
		return nil
	}
	return os.Setenv("PATH", current)
}

func pathListed(dirs []string, dir string) bool {
	for _, existing := range dirs {
		if strings.EqualFold(filepath.Clean(existing), filepath.Clean(dir)) {
			return true
		}
	}
	return false
}

func directGitPath(path string) string {
	if !strings.EqualFold(filepath.Base(path), "git.exe") || !strings.EqualFold(filepath.Base(filepath.Dir(path)), "cmd") {
		return path
	}
	direct := filepath.Join(filepath.Dir(filepath.Dir(path)), "mingw64", "bin", "git.exe")
	if info, err := os.Stat(direct); err == nil && !info.IsDir() {
		return direct
	}
	return path
}

func physicalPath(path string) (string, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	for range 40 {
		// A link part is replaced before EvalSymlinks runs: on Windows a junction
		// below the resolved directory makes EvalSymlinks fail outright.
		next, changed, err := replaceLinkPart(path)
		if err != nil {
			return "", err
		}
		if !changed {
			next, err = filepath.EvalSymlinks(path)
			if err != nil {
				return "", err
			}
			changed = next != path
		}
		path = next
		if !changed {
			return path, nil
		}
	}
	return "", errors.New("too many directory links in project path")
}

func replaceLinkPart(path string) (string, bool, error) {
	for part := path; ; part = filepath.Dir(part) {
		info, err := os.Lstat(part)
		if err != nil {
			return "", false, err
		}
		if info.Mode()&os.ModeIrregular != 0 {
			target, err := os.Readlink(part)
			if err != nil {
				return "", false, err
			}
			rest, err := filepath.Rel(part, path)
			if err != nil {
				return "", false, err
			}
			if !filepath.IsAbs(target) {
				target = filepath.Join(filepath.Dir(part), target)
			}
			return filepath.Join(target, rest), true, nil
		}
		if filepath.Dir(part) == part {
			return path, false, nil
		}
	}
}

type commandOutput struct {
	data      bytes.Buffer
	limit     int
	truncated bool
}

func (b *commandOutput) Write(p []byte) (int, error) {
	n := len(p)
	if len(p) > b.limit-b.data.Len() {
		p = p[:b.limit-b.data.Len()]
		b.truncated = true
	}
	_, err := b.data.Write(p)
	return n, err
}

func gitEnvironment(extra []string, network bool) []string {
	var env []string
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if !strings.HasPrefix(strings.ToUpper(key), "GIT_") {
			env = append(env, entry)
		}
	}
	system := "GIT_CONFIG_NOSYSTEM=1"
	if network {
		system = "GIT_CONFIG_NOSYSTEM=0"
	}
	return append(append(env, "GIT_TERMINAL_PROMPT=0", system), extra...)
}

// An explicit stdout writer receives command data without affecting diagnostics.
func (r *Repo) executeGit(ctx context.Context, dir string, input io.Reader, env []string, stdout io.Writer, limit int, args ...string) ([]byte, bool, error) {
	i := gitSubcommand(args)
	if i == len(args) || (strings.HasPrefix(args[i], "-") && args[i] != "--version") {
		return nil, false, errors.New("git requires a subcommand, not global options")
	}
	class := classifyGit(args)
	operation := "git " + args[i]
	if class != gitNetwork {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		unlock, err := r.lock.Lock(ctx, class == gitWrite)
		if err != nil {
			return nil, false, gitCommandError(operation, err, "")
		}
		defer unlock()
	}
	if class == gitRead {
		env = append(append([]string(nil), env...), "GIT_OPTIONAL_LOCKS=0")
	}
	hooks, err := os.MkdirTemp("", "theora-hooks-")
	if err != nil {
		return nil, false, fmt.Errorf("create empty hooks directory: %w", err)
	}
	defer os.Remove(hooks)
	cmd := exec.CommandContext(ctx, r.executable, gitArguments(dir, hooks, args, class)...)
	cmd.WaitDelay = 5 * time.Second
	// Network commands may need credentials in Git for Windows' system gitconfig.
	cmd.Env = gitEnvironment(env, class == gitNetwork)
	cmd.Stdin, cmd.Stdout = input, stdout
	return runCommand(ctx, cmd, limit, operation)
}

func (r *Repo) run(ctx context.Context, dir string, input io.Reader, env []string, args ...string) ([]byte, error) {
	out, truncated, err := r.executeGit(ctx, dir, input, env, nil, outputLimit/2, args...)
	if err != nil {
		return nil, err
	}
	if truncated {
		return nil, errors.New("git output exceeded capture limit")
	}
	return out, nil
}
