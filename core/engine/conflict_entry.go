package engine

import (
	"context"
	"fmt"
)

func (e *Engine) adoptConflictCommit(ctx context.Context, a *attemptState, repo Git, head string, next mergedNext) error {
	hasBase, err := repo.IsAncestor(ctx, next.Base, head)
	if err != nil {
		return err
	}
	hasCandidate, err := repo.IsAncestor(ctx, next.PreviousCandidate, head)
	if err != nil {
		return err
	}
	if !hasBase || !hasCandidate || repo.PendingMerge(ctx, a.worktree) {
		return fmt.Errorf("conflict worktree HEAD does not match candidate")
	}
	dirty, err := repo.Dirty(ctx, a.worktree)
	if err != nil {
		return err
	}
	if !dirty {
		a.capturedHead = head
	}
	return nil
}
