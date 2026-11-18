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
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
)

const outputLimit = 1 << 20

type Repo struct {
	path, branch string
	executable   string
	refs         *refNames
}

// WithBranch copies share admission so changing the selected branch cannot bypass it.
type refNames struct {
	mu    sync.Mutex
	valid map[string]bool
	lock  repoLock
}

func (r *Repo) checkRef(ctx context.Context, branch string) error {
	r.refs.mu.Lock()
	known := r.refs.valid[branch]
	r.refs.mu.Unlock()
	if known {
		return nil
	}
	if _, err := r.run(ctx, r.path, nil, nil, "check-ref-format", "refs/heads/"+branch); err != nil {
		return err
	}
	r.refs.mu.Lock()
	r.refs.valid[branch] = true
	r.refs.mu.Unlock()
	return nil
}

func (r *Repo) WithBranch(ctx context.Context, branch string) (*Repo, error) {
	next := &Repo{path: r.path, branch: branch, executable: r.executable, refs: r.refs}
	if err := next.checkRef(ctx, branch); err != nil {
		return nil, err
	}
	if _, err := next.Head(ctx); err != nil {
		return nil, err
	}
	return next, nil
}

func Open(ctx context.Context, projectPath, branch string) (*Repo, error) {
	path, err := physicalPath(projectPath)
	if err != nil {
		return nil, fmt.Errorf("physical project path: %w", err)
	}
	executable, err := gitExecutable()
	if err != nil {
		return nil, err
	}
	r := &Repo{path: path, branch: branch, executable: executable, refs: &refNames{valid: map[string]bool{}}}
	version, err := r.run(ctx, path, nil, nil, "--version")
	if err != nil {
		return nil, err
	}
	if err := checkVersion(string(version)); err != nil {
		return nil, err
	}
	if failures := r.rootChecks(ctx, false); len(failures) > 0 {
		return nil, errors.Join(failures...)
	}
	if err := r.checkRef(ctx, branch); err != nil {
		return nil, err
	}
	if _, err := r.Head(ctx); err != nil {
		return nil, err
	}
	return r, nil
}

func InspectProject(ctx context.Context, projectPath string) (*Repo, string, []error) {
	path, err := physicalPath(projectPath)
	if err != nil {
		return nil, "", []error{fmt.Errorf("project path must be a directory: %w", err)}
	}
	executable, err := gitExecutable()
	if err != nil {
		return nil, "", []error{err}
	}
	r := &Repo{path: path, executable: executable, refs: &refNames{valid: map[string]bool{}}}
	failures := r.rootChecks(ctx, true)
	version, err := r.run(ctx, path, nil, nil, "--version")
	if err == nil {
		err = checkVersion(string(version))
	}
	if err != nil {
		failures = append(failures, err)
	}
	head, _ := r.run(ctx, path, nil, nil, "symbolic-ref", "-q", "--short", "HEAD")
	return r, strings.TrimSpace(string(head)), failures
}

// The registry needs a single path spelling to identify each project.
func PhysicalPath(path string) (string, error) {
	return physicalPath(path)
}

func CheckProjectWorktreePath(projectPath string) error {
	return checkPathLength(filepath.Join(projectPath, ".theora", "worktrees", "integration"))
}

func (r *Repo) rootChecks(ctx context.Context, allowNew bool) []error {
	var failures []error
	if err := checkPathLength(filepath.Join(r.path, ".theora", "worktrees", "integration")); err != nil {
		failures = append(failures, err)
	}
	info, err := os.Stat(r.path)
	if err != nil || !info.IsDir() {
		return append(failures, errors.New("project path must be a directory"))
	}
	info, err = os.Lstat(filepath.Join(r.path, ".git"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		failures = append(failures, fmt.Errorf("project git directory: %w", err))
	} else if err == nil && !info.IsDir() {
		failures = append(failures, errors.New("linked worktree cannot be a project root (.git must be a directory)"))
	} else if err != nil && !allowNew {
		failures = append(failures, errors.New("project git directory is missing"))
	}
	return append(failures, r.repositoryChecks(ctx, allowNew && errors.Is(err, os.ErrNotExist))...)
}

func (r *Repo) repositoryChecks(ctx context.Context, allowAbsent bool) []error {
	var failures []error
	bare, gitErr := r.run(ctx, r.path, nil, nil, "rev-parse", "--is-bare-repository")
	if gitErr != nil {
		if !allowAbsent {
			failures = append(failures, gitErr)
		}
		return failures
	}
	if strings.TrimSpace(string(bare)) == "true" {
		return append(failures, errors.New("bare repository is not supported"))
	}
	top, gitErr := r.run(ctx, r.path, nil, nil, "rev-parse", "--show-toplevel")
	if gitErr != nil {
		failures = append(failures, gitErr)
	} else if !samePath(r.path, strings.TrimSpace(string(top))) {
		failures = append(failures, errors.New("project path must equal repository toplevel"))
	}
	return failures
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

// RefreshPath keeps existing command precedence when tools are installed during a run.
func RefreshPath() error { return refreshPath(installedGitPaths()) }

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

func (r *Repo) LocalIndex(ctx context.Context, index string, args ...string) (string, error) {
	if classifyGit(args) == gitNetwork {
		return "", errors.New("git LocalIndex refuses network subcommands")
	}
	// Validation status must not refresh the user's index as a side effect.
	env := []string{"GIT_OPTIONAL_LOCKS=0"}
	if index != "" {
		env = append(env, "GIT_INDEX_FILE="+index)
	}
	out, err := r.run(ctx, r.path, nil, env, args...)
	return strings.TrimSpace(string(out)), err
}

func checkVersion(version string) error {
	parts := strings.Split(strings.TrimPrefix(strings.TrimSpace(version), "git version "), ".")
	if len(parts) < 2 {
		return fmt.Errorf("unrecognized git version: %s", version)
	}
	major, e1 := strconv.Atoi(parts[0])
	minor, e2 := strconv.Atoi(parts[1])
	if e1 != nil || e2 != nil {
		return fmt.Errorf("unrecognized git version: %s", version)
	}
	if major < 2 || (major == 2 && minor < 36) {
		return errors.New("git 2.36 or newer is required")
	}
	return nil
}

func samePath(a, b string) bool {
	left, e1 := os.Stat(a)
	right, e2 := os.Stat(b)
	return e1 == nil && e2 == nil && os.SameFile(left, right)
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

func checkPathLength(path string) error {
	if len([]rune(path)) > 200 {
		return errors.New("worktree path exceeds 200 characters")
	}
	return nil
}

func (r *Repo) Head(ctx context.Context) (string, error) {
	out, err := r.run(ctx, r.path, nil, nil, "rev-parse", "--verify", "refs/heads/"+r.branch+"^{commit}")
	return strings.TrimSpace(string(out)), err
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

func (r *Repo) execute(ctx context.Context, dir string, input io.Reader, env []string, limit int, args ...string) ([]byte, bool, error) {
	result, truncated, err := r.executeCommand(ctx, dir, input, env, limit, args...)
	return []byte(result.Stdout), truncated, err
}

func (r *Repo) executeCommand(ctx context.Context, dir string, input io.Reader, env []string, limit int, args ...string) (CommandResult, bool, error) {
	return r.executeGit(ctx, dir, input, env, nil, limit, args...)
}

// An explicit stdout writer receives command data without affecting diagnostics.
func (r *Repo) executeGit(ctx context.Context, dir string, input io.Reader, env []string, stdout io.Writer, limit int, args ...string) (CommandResult, bool, error) {
	i := gitSubcommand(args)
	if i == len(args) || (strings.HasPrefix(args[i], "-") && args[i] != "--version") {
		return CommandResult{ExitCode: -1}, false, errors.New("git requires a subcommand, not global options")
	}
	class := classifyGit(args)
	operation := "git " + args[i]
	if class != gitNetwork {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		unlock, err := r.refs.lock.Lock(ctx, class == gitWrite)
		if err != nil {
			return CommandResult{ExitCode: -1}, false, gitCommandError(operation, err, "")
		}
		defer unlock()
	}
	if class == gitRead {
		env = append(append([]string(nil), env...), "GIT_OPTIONAL_LOCKS=0")
	}
	hooks, err := os.MkdirTemp("", "theora-hooks-")
	if err != nil {
		return CommandResult{ExitCode: -1}, false, fmt.Errorf("create empty hooks directory: %w", err)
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
	out, truncated, err := r.execute(ctx, dir, input, env, outputLimit/2, args...)
	if err != nil {
		return nil, err
	}
	if truncated {
		return nil, errors.New("git output exceeded capture limit")
	}
	return out, nil
}

func (r *Repo) Local(ctx context.Context, dir string, args ...string) (string, error) {
	if classifyGit(args) == gitNetwork {
		return "", errors.New("git Local refuses network subcommands")
	}
	out, err := r.run(ctx, dir, nil, nil, args...)
	return string(out), err
}

func commitID(value string) error {
	if len(value) != 40 && len(value) != 64 {
		return errors.New("expected a full commit object id")
	}
	for _, c := range value {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return errors.New("invalid commit object id")
		}
	}
	return nil
}
