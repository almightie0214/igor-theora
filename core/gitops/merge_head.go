package gitops

import (
	"context"
	"errors"
	"os/exec"
	"strings"
)

var ErrMergeRefused = errors.New("git refused to start merge")

// MergeHead leaves conflicting files and MERGE_HEAD for the caller to resolve.
func (r *Repo) MergeHead(ctx context.Context, worktree, commit string) ([]string, error) {
	if err := commitID(commit); err != nil {
		return nil, err
	}
	path, err := r.taskTree(ctx, worktree)
	if err != nil {
		return nil, err
	}
	_, err = r.run(ctx, path, nil, nil, "-c", "user.name=Theora Implementer", "-c", "user.email=theora@local", "merge", "--no-ff", "--no-edit", commit)
	if err == nil {
		return nil, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return nil, err
	}
	if !r.PendingMerge(ctx, path) {
		return nil, errors.Join(ErrMergeRefused, err)
	}
	return r.ConflictFiles(ctx, path)
}

func (r *Repo) ConflictFiles(ctx context.Context, worktree string) ([]string, error) {
	path, err := r.taskTree(ctx, worktree)
	if err != nil {
		return nil, err
	}
	out, err := r.run(ctx, path, nil, nil, "diff", "--name-only", "--diff-filter=U", "-z")
	return nulNames(out), err
}

func (r *Repo) CommitParents(ctx context.Context, commit string) ([]string, error) {
	if err := commitID(commit); err != nil {
		return nil, err
	}
	out, err := r.run(ctx, r.path, nil, nil, "show", "-s", "--format=%P", commit)
	return strings.Fields(string(out)), err
}

func (r *Repo) PendingMerge(ctx context.Context, worktree string) bool {
	path, err := r.taskTree(ctx, worktree)
	if err != nil {
		return false
	}
	_, err = r.run(ctx, path, nil, nil, "rev-parse", "--verify", "MERGE_HEAD")
	return err == nil
}

func (r *Repo) AbortMerge(ctx context.Context, worktree string) error {
	path, err := r.taskTree(ctx, worktree)
	if err != nil {
		return err
	}
	_, err = r.run(ctx, path, nil, nil, "merge", "--abort")
	return err
}

func (r *Repo) UpstreamLog(ctx context.Context, from, to string) ([]string, error) {
	revisions, err := diffRange(from, to)
	if err != nil {
		return nil, err
	}
	out, err := r.run(ctx, r.path, nil, nil, "log", "--oneline", "--abbrev=12", "-n", "50", revisions)
	if err != nil {
		return nil, err
	}
	text := strings.TrimSpace(string(out))
	if text == "" {
		return nil, nil
	}
	return strings.Split(text, "\n"), nil
}

// StageFiles includes renamed destinations but excludes deletions.
func (r *Repo) StageFiles(ctx context.Context, worktree string) ([]string, error) {
	path, err := r.taskTree(ctx, worktree)
	if err != nil {
		return nil, err
	}
	if _, err := r.run(ctx, path, nil, nil, "add", "-A"); err != nil {
		return nil, err
	}
	out, err := r.run(ctx, path, nil, nil, "diff", "--name-only", "--cached", "--no-renames", "--diff-filter=d", "-z")
	return nulNames(out), err
}

func nulNames(out []byte) []string {
	if len(out) == 0 {
		return nil
	}
	return strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
}
