package engine

import (
	"context"
	"errors"
	"fmt"

	"github.com/almightie0214/igor-theora/core/gitops"
)

// The model may finish the merge itself; an unchanged submit still uses HEAD, but only after the staged marker check.
func (e *Engine) captureConflictHead(ctx context.Context, a *attemptState, cause error) (bool, error) {
	if !errors.Is(cause, gitops.ErrNothingToCommit) || a.conflictTree == nil {
		return false, nil
	}
	repo, err := e.repo(ctx, a.branch)
	if err != nil {
		return false, err
	}
	head, err := repo.Head(ctx)
	if err != nil {
		return false, err
	}
	included, err := repo.IsAncestor(ctx, a.base, head)
	if err != nil {
		return false, err
	}
	if !included || repo.PendingMerge(ctx, a.worktree) {
		return false, nil
	}
	a.candidate = head
	a.result = map[string]any{"candidate_commit": head, "unchanged": true}
	return true, nil
}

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
	// A continued engine merge finished before any request can skip capture; a conflict marker round always submits.
	if next.Kind == "conflict_unresolved" {
		return nil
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
