package studio

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/internal/nativeprocess"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Git worktree add passes <path>/.git as GIT_DIR to its checkout child. On
// Windows setup_explicit_git_dir rejects more than PATH_MAX-40 bytes even with
// core.longpaths enabled. Relative input avoids that limit without relocating
// the checkout, shortening its identity, or changing its physical lease.
func worktreeAddPath(r WorktreeReceipt) (string, error) {
	path := r.Path
	if relative, err := filepath.Rel(r.GitRepository, r.Path); err == nil && len(relative) < len(path) {
		path = relative
	}
	if runtime.GOOS == "windows" && len(filepath.ToSlash(filepath.Join(path, ".git"))) > 220 {
		return "", errors.New("worktree Git path exceeds Windows GIT_DIR limit; choose closer repository and allocation roots")
	}
	return path, nil
}

// Git runs with the process owner's executable, but never inherited repository,
// index or object overrides. Hooks cannot turn allocation into arbitrary effects.
func worktreeCommand(ctx context.Context, repo string, args ...string) (string, error) {
	cmd := newWorktreeGitCommand(ctx, repo, args...)
	out, err := runWorktreeGit(cmd)
	if err != nil {
		return "", fmt.Errorf("worktree Git %s failed: %w", args[0], err)
	}
	return strings.TrimSpace(string(out)), nil
}

// Machine-readable output never includes diagnostics. Log diagnostics even on
// success; callers may deliberately replace a Git error with a domain error.
func runWorktreeGit(cmd *nativeprocess.Cmd) ([]byte, error) {
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if stderr.Len() > 0 {
		slog.Warn("Git diagnostic", "event", "studio_git_diagnostic", "diagnostic", stderr.String(), "error", err)
	}
	if err != nil {
		return stdout.Bytes(), fmt.Errorf("%w; stdout: %s; stderr: %s", err, stdout.Bytes(), stderr.Bytes())
	}
	return stdout.Bytes(), nil
}

type boundedGitOutput struct {
	data      []byte
	limit     int
	truncated bool
}

func (b *boundedGitOutput) Write(p []byte) (int, error) {
	remaining := b.limit - len(b.data)
	if remaining > 0 {
		b.data = append(b.data, p[:min(len(p), remaining)]...)
	}
	b.truncated = b.truncated || len(p) > remaining
	return len(p), nil
}

func runWorktreeGitBounded(cmd *nativeprocess.Cmd, limit int) ([]byte, bool, error) {
	stdout := boundedGitOutput{limit: limit}
	stderr := boundedGitOutput{limit: limit}
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if len(stderr.data) > 0 {
		slog.Warn("Git diagnostic", "event", "studio_git_diagnostic", "diagnostic", string(stderr.data), "truncated", stderr.truncated, "error", err)
	}
	if err != nil {
		return stdout.data, !stdout.truncated, fmt.Errorf("%w; stdout: %s; stderr: %s", err, stdout.data, stderr.data)
	}
	return stdout.data, !stdout.truncated, nil
}

func newWorktreeGitCommand(ctx context.Context, repo string, args ...string) *nativeprocess.Cmd {
	command := []string{"-C", repo, "-c", "core.hooksPath=", "-c", "submodule.recurse=false"}
	if runtime.GOOS == "windows" {
		command = append(command, "-c", "core.longpaths=true")
	}
	cmd := nativeprocess.CommandContext(ctx, "git", append(command, args...)...)
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(entry), "GIT_") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_TERMINAL_PROMPT=0", "GIT_NO_REPLACE_OBJECTS=1", "GIT_NO_LAZY_FETCH=1", "GIT_OPTIONAL_LOCKS=0")
	return cmd
}

func exactGitOID(value string) bool {
	if len(value) != 40 && len(value) != 64 {
		return false
	}
	for _, c := range value {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func physicalDirectory(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", errors.New("absolute worktree directory required")
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(real)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", errors.New("worktree path is not a directory")
	}
	return filepath.Clean(real), nil
}

func gitPhysicalPath(ctx context.Context, repo, option string) (string, error) {
	path, err := worktreeCommand(ctx, repo, "rev-parse", "--path-format=absolute", option)
	if err != nil {
		return "", err
	}
	return physicalDirectory(path)
}

func validateOwnedWorktree(ctx context.Context, r WorktreeReceipt) error {
	// A symlink/junction replacement is not ownership, even if it leads to Git.
	path, err := physicalDirectory(r.Path)
	if err != nil {
		return err
	}
	if path != r.Path {
		return ErrConflict
	}
	for option, want := range map[string]string{"--show-toplevel": r.Path, "--git-common-dir": r.CommonDir, "--absolute-git-dir": r.GitDir} {
		actual, err := gitPhysicalPath(ctx, r.Path, option)
		if err != nil {
			return err
		}
		if actual != want {
			return ErrConflict
		}
	}
	// The back pointer and allocation-specific lock prove the Git registration
	// still names this checkout. A copied .git file alone cannot satisfy this.
	back, err := os.ReadFile(filepath.Join(r.GitDir, "gitdir"))
	if err != nil {
		return err
	}
	if filepath.Clean(strings.TrimSpace(string(back))) != filepath.Join(r.Path, ".git") {
		return ErrConflict
	}
	lock, err := os.ReadFile(filepath.Join(r.GitDir, "locked"))
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(lock)) != r.Owner {
		return ErrConflict
	}
	branch, err := worktreeCommand(ctx, r.Path, "symbolic-ref", "HEAD")
	if err != nil {
		return err
	}
	if branch != r.WorktreeBranchRef {
		return ErrConflict
	}
	_, err = worktreeCommand(ctx, r.Path, "merge-base", "--is-ancestor", r.BaseCommit, "HEAD")
	return err
}
