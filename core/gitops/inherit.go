package gitops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Carry commits every non-ignored change with the fixed carry message.
// An already clean worktree returns ErrNothingToCommit and the current HEAD.
func (r *Repo) Carry(ctx context.Context, worktree, goal, task string, attempt int) (string, error) {
	if strings.ContainsAny(goal, "\r\n") || strings.ContainsAny(task, "\r\n") || goal == "" || task == "" || attempt < 1 {
		return "", errors.New("carry needs a goal, task and positive attempt")
	}
	path, err := r.treePath(worktree)
	if err != nil {
		return "", err
	}
	if _, err := r.run(ctx, path, nil, nil, "add", "-A"); err != nil {
		return "", err
	}
	status, err := r.run(ctx, path, nil, nil, "status", "--porcelain")
	if err != nil {
		return "", err
	}
	if len(status) == 0 {
		return r.WorktreeHead(ctx, path)
	}
	text := fmt.Sprintf("theora carry %s/%s a%d\n", goal, task, attempt)
	if _, err := r.run(ctx, path, strings.NewReader(text), nil, "-c", "user.name=Theora Implementer", "-c", "user.email=theora@local", "commit", "-q", "-F", "-"); err != nil {
		return "", err
	}
	return r.WorktreeHead(ctx, path)
}

// WorktreeHead reads HEAD without requiring the ownership file to already match.
func (r *Repo) WorktreeHead(ctx context.Context, worktree string) (string, error) {
	path, err := r.treePath(worktree)
	if err != nil {
		return "", err
	}
	out, err := r.run(ctx, path, nil, nil, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	id := strings.TrimSpace(string(out))
	if err := commitID(id); err != nil {
		return "", err
	}
	return id, nil
}

// Dirty reports uncommitted non-ignored changes. Ownership may be mid-move.
func (r *Repo) Dirty(ctx context.Context, worktree string) (bool, error) {
	path, err := r.treePath(worktree)
	if err != nil {
		return false, err
	}
	out, err := r.run(ctx, path, nil, nil, "status", "--porcelain")
	if err != nil {
		return false, err
	}
	return len(out) > 0, nil
}

// BranchExists reports a local branch ref. A missing ref is false, not an error.
func (r *Repo) BranchExists(ctx context.Context, branch string) (bool, error) {
	if branch == "" || strings.ContainsAny(branch, " \t\r\n") {
		return false, errors.New("branch name is empty")
	}
	_, err := r.run(ctx, r.path, nil, nil, "show-ref", "--verify", "--quiet", "refs/heads/"+branch)
	if err == nil {
		return true, nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return false, nil
	}
	return false, err
}

// RenameBranch renames a task branch without force.
func (r *Repo) RenameBranch(ctx context.Context, from, to string) error {
	if !strings.HasPrefix(from, "theora/") || !strings.HasPrefix(to, "theora/") || from == to {
		return errors.New("refusing to rename a non-task branch")
	}
	_, err := r.run(ctx, r.path, nil, nil, "branch", "-m", from, to)
	return err
}

// MoveWorktree moves a registered worktree. It does not pass force.
func (r *Repo) MoveWorktree(ctx context.Context, from, to string) error {
	from, err := r.treePath(from)
	if err != nil {
		return err
	}
	to, err = r.treePath(to)
	if err != nil {
		return err
	}
	_, err = r.run(ctx, r.path, nil, nil, "worktree", "move", from, to)
	return err
}

// RegisteredBranch returns the branch checked out at path, without the refs/heads prefix.
func (r *Repo) RegisteredBranch(ctx context.Context, path string) (string, bool, error) {
	path, err := r.treePath(path)
	if err != nil {
		return "", false, err
	}
	trees, err := r.checkouts(ctx)
	if err != nil {
		return "", false, err
	}
	for _, tree := range trees {
		if samePath(path, tree.path) || strings.EqualFold(filepath.Clean(path), filepath.Clean(tree.path)) {
			return strings.TrimPrefix(tree.branch, "refs/heads/"), true, nil
		}
	}
	return "", false, nil
}

// Confirmed reports that the ownership file, branch, and registration all match.
func (r *Repo) Confirmed(ctx context.Context, path, branch string) bool {
	path, err := r.treePath(path)
	if err != nil {
		return false
	}
	ok, err := r.treeRegistration(ctx, path, branch)
	return err == nil && ok
}

// WriteOwner records the branch that owns a task worktree.
func (r *Repo) WriteOwner(path, branch string) error {
	path, err := r.treePath(path)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(branch, "theora/") {
		return errors.New("refusing to own a non-task branch")
	}
	return os.WriteFile(path+".owner", []byte(branch), 0600)
}

// RemoveOwner deletes an ownership file. A missing file is success.
func (r *Repo) RemoveOwner(path string) error {
	path, err := r.treePath(path)
	if err != nil {
		return err
	}
	if err := os.Remove(path + ".owner"); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// RemoveRegistered removes a task worktree even when the ownership file still
// names the branch from before a rename. It leaves the branch and ownership file
// for the caller to remove after judging all checkouts in an interrupted move.
func (r *Repo) RemoveRegistered(ctx context.Context, path string) error {
	path, err := r.treePath(path)
	if err != nil {
		return err
	}
	branch, ok, err := r.RegisteredBranch(ctx, path)
	if err != nil {
		return err
	}
	if ok {
		if !strings.HasPrefix(branch, "theora/") {
			return errors.New("refusing to remove a non-task worktree")
		}
		if err := r.removeRegistered(ctx, path); err != nil {
			return err
		}
	}
	return nil
}

// DeleteTaskBranch deletes a task branch that is not checked out.
func (r *Repo) DeleteTaskBranch(ctx context.Context, branch string) error {
	if !strings.HasPrefix(branch, "theora/") {
		return errors.New("refusing to delete a non-task branch")
	}
	return r.removeTaskBranch(ctx, branch)
}

// MergeHead merges head into the worktree with a non-fast-forward commit.
// A conflict is aborted and returned as ErrMergeConflict.
func (r *Repo) MergeHead(ctx context.Context, worktree, head string) error {
	if err := commitID(head); err != nil {
		return err
	}
	path, err := r.treePath(worktree)
	if err != nil {
		return err
	}
	_, err = r.run(ctx, path, nil, nil, "-c", "user.name=Theora Implementer", "-c", "user.email=theora@local", "merge", "--no-ff", "--no-edit", head)
	if err == nil {
		return nil
	}
	aborted := r.abortMerge(ctx, path, err)
	var conflict *ErrMergeConflict
	if errors.As(aborted, &conflict) {
		return aborted
	}
	return aborted
}
