package engine

import (
	"context"
)

func (e *Engine) prepare(ctx context.Context, a *attemptState) error {
	if err := e.history(ctx, a); err != nil {
		return err
	}
	if err := e.freshTree(ctx, a); err != nil {
		return err
	}
	// Lessons for every round of this attempt come from this base.
	a.packetBase = a.base
	if err := e.taskPacket(ctx, a); err != nil {
		return err
	}
	return e.selectRelevant(ctx, a)
}

func (e *Engine) freshTree(ctx context.Context, a *attemptState) error {
	if err := e.removePriorTrees(ctx, a.task); err != nil {
		return err
	}
	var base, head string
	var err error
	if a.task.Reverts != "" {
		base, head, err = e.revertStart(ctx, a.task.Reverts)
	} else {
		base, err = e.attemptHead(ctx, a)
		head = base
	}
	if err != nil {
		return err
	}
	a.base = base
	a.result = map[string]string{"base_commit": base, "head_commit": head}
	return e.deps.Git.AddWorktree(ctx, a.worktree, a.branch, head)
}

func shortID(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

func (e *Engine) treeHead(ctx context.Context, worktree string) (string, error) {
	repo, err := e.repo(ctx, e.deps.Branch)
	if err != nil {
		return "", err
	}
	return repo.WorktreeHead(ctx, worktree)
}
