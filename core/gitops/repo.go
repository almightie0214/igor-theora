// Package gitops operates local repositories through the Git CLI.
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
)

const outputLimit = 1 << 20

// Repo refers to a primary, non-bare repository and its integration branch.
// The engine serializes integration operations.
type Repo struct {
	path, branch string
	refs         *refNames
}

// refNames remembers branch names that passed check-ref-format. Copies of a
// Repo share it; a failed name is never stored and is checked again.
//
// trees runs worktree and branch commands one at a time for this repository
// and every WithBranch copy. git worktree add creates .git/worktrees/<name>
// before it writes the files in that entry, and another Git process that reads
// the worktree list in that window exits 128 ("failed to read
// .git/worktrees/<name>/commondir"). worktree commands change or read that
// list, and branch commands read it to find checked-out branches.
// rev-parse reads repository configuration and the worktree registry, so it
// also waits for branch and worktree commands. Network publication stays outside
// this lock and does not write upstream configuration.
type refNames struct {
	mu    sync.Mutex
	valid map[string]bool
	trees sync.Mutex
}

// checkRef validates refs/heads/<branch>, asking Git only for a new name.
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

// WithBranch returns a Repo for the same validated repository on another
// branch. Only the branch name and its commit are checked; r is unchanged.
func (r *Repo) WithBranch(ctx context.Context, branch string) (*Repo, error) {
	next := &Repo{path: r.path, branch: branch, refs: r.refs}
	if err := next.checkRef(ctx, branch); err != nil {
		return nil, err
	}
	if _, err := next.Head(ctx); err != nil {
		return nil, err
	}
	return next, nil
}

// Open validates the repository without changing its refs or working files.
func Open(ctx context.Context, projectPath, branch string) (*Repo, error) {
	path, err := filepath.Abs(projectPath)
	if err != nil {
		return nil, fmt.Errorf("project path: %w", err)
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return nil, fmt.Errorf("physical project path: %w", err)
	}
	r := &Repo{path: path, branch: branch, refs: &refNames{valid: map[string]bool{}}}
	version, err := r.run(ctx, path, nil, nil, "--version")
	if err != nil {
		return nil, err
	}
	if err := checkVersion(string(version)); err != nil {
		return nil, err
	}
	bare, err := r.run(ctx, path, nil, nil, "rev-parse", "--is-bare-repository")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(string(bare)) == "true" {
		return nil, errors.New("bare repository is not supported")
	}
	top, err := r.run(ctx, path, nil, nil, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, err
	}
	if !samePath(path, strings.TrimSpace(string(top))) {
		return nil, errors.New("project path must equal repository toplevel")
	}
	info, err := os.Stat(filepath.Join(path, ".git"))
	if err != nil {
		return nil, fmt.Errorf("project git directory: %w", err)
	}
	if !info.IsDir() {
		return nil, errors.New("linked worktree cannot be a project root")
	}
	if err := r.checkRef(ctx, branch); err != nil {
		return nil, err
	}
	if _, err := r.Head(ctx); err != nil {
		return nil, err
	}
	if err := checkPathLength(filepath.Join(path, ".theora", "worktrees", "integration")); err != nil {
		return nil, err
	}
	return r, nil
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

func checkPathLength(path string) error {
	// Apply the portable limit on every host; no platform-specific API contract.
	if len([]rune(path)) > 200 {
		return errors.New("worktree path exceeds 200 characters")
	}
	return nil
}

func (r *Repo) Head(ctx context.Context) (string, error) {
	out, err := r.run(ctx, r.path, nil, nil, "rev-parse", "--verify", "refs/heads/"+r.branch+"^{commit}")
	return strings.TrimSpace(string(out)), err
}

// commandOutput drains Git while retaining at most its byte limit.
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

func gitEnvironment(extra []string) []string {
	var env []string
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if !strings.HasPrefix(strings.ToUpper(key), "GIT_") {
			env = append(env, entry)
		}
	}
	return append(append(env, "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_NOSYSTEM=1"), extra...)
}

func (r *Repo) execute(ctx context.Context, dir string, input io.Reader, env []string, limit int, args ...string) ([]byte, bool, error) {
	result, truncated, err := r.executeCommand(ctx, dir, input, env, limit, args...)
	return []byte(result.Stdout), truncated, err
}

// executeCommand is the only Git process entry point, including version checks.
func (r *Repo) executeCommand(ctx context.Context, dir string, input io.Reader, env []string, limit int, args ...string) (CommandResult, bool, error) {
	if args[0] == "worktree" || args[0] == "branch" || args[0] == "rev-parse" {
		r.refs.trees.Lock()
		defer r.refs.trees.Unlock()
	}
	hooks, err := os.MkdirTemp("", "theora-hooks-")
	if err != nil {
		return CommandResult{ExitCode: -1}, false, fmt.Errorf("create empty hooks directory: %w", err)
	}
	defer os.Remove(hooks)
	argv := []string{"-C", dir, "-c", "core.hooksPath=" + hooks, "-c", "commit.gpgsign=false", "-c", "advice.detachedHead=false"}
	cmd := exec.CommandContext(ctx, "git", append(argv, args...)...)
	cmd.Env = gitEnvironment(env)
	cmd.Stdin = input
	// Diagnostics stay in the returned record, never in the error message.
	return runCommand(ctx, cmd, limit, "git "+args[0])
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
