package gitops

import (
	"context"
	"errors"
	"strings"
)

// FastForwardTask moves only the owned task worktree. A descendant of the
// merged commit is left alone; otherwise only the recorded candidate may move.
func (r *Repo) FastForwardTask(ctx context.Context, worktree, commit, previous string) error {
	if !strings.HasPrefix(r.branch, "theora/") {
		return errors.New("fast-forward requires a task branch")
	}
	if err := commitID(commit); err != nil {
		return err
	}
	if err := commitID(previous); err != nil {
		return err
	}
	path, err := r.treePath(worktree)
	if err != nil {
		return err
	}
	if err := r.ownedTree(ctx, path, r.branch); err != nil {
		return err
	}
	head, err := r.WorktreeHead(ctx, path)
	if err != nil {
		return err
	}
	ancestor, err := r.IsAncestor(ctx, commit, head)
	if err != nil || ancestor {
		return err
	}
	if head != previous {
		return errors.New("task HEAD differs from merged tree and prior candidate")
	}
	_, err = r.run(ctx, path, nil, nil, "merge", "--ff-only", commit)
	return err
}
