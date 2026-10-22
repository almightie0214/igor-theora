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

func (r *Repo) RenameBranch(ctx context.Context, from, to string) error {
	if !strings.HasPrefix(from, "theora/") || !strings.HasPrefix(to, "theora/") || from == to {
		return errors.New("refusing to rename a non-task branch")
	}
	_, err := r.run(ctx, r.path, nil, nil, "branch", "-m", from, to)
	return err
}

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

func (r *Repo) Confirmed(ctx context.Context, path, branch string) bool {
	path, err := r.treePath(path)
	if err != nil {
		return false
	}
	ok, err := r.treeRegistration(ctx, path, branch)
	return err == nil && ok
}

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

// An interrupted move requires checking every checkout before deleting the branch or owner.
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

func (r *Repo) DeleteTaskBranch(ctx context.Context, branch string) error {
	if !strings.HasPrefix(branch, "theora/") {
		return errors.New("refusing to delete a non-task branch")
	}
	return r.removeTaskBranch(ctx, branch)
}
