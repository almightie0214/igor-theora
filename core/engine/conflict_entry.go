package engine

import (
	"context"
	"errors"
	"fmt"

	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/store"
)

func conflictStartsRound(a *attemptState, last store.Run, found bool) bool {
	if a.conflictTree == nil {
		return false
	}
	return conflictContinue(last) != nil || last.Stage == "implement" && !found && last.Round == a.conflictTree.Round+1
}

func mergedStartsRound(a *attemptState, last store.Run, found bool) bool {
	if a.mergedTree == nil {
		return false
	}
	return (last.Stage == "merge" || integrationGate(last)) && last.Round == a.mergedTree.Round || last.Stage == "implement" && !found && last.Round == a.mergedTree.Round+1
}

func applyCaptureResult(a *attemptState, run store.Run, value attemptRunResult) error {
	if conflictContinue(run) != nil {
		return applyConflictNext(a, run)
	}
	if value.CandidateCommit == "" {
		if sameAsInterrupted(run) {
			return nil
		}
		return fmt.Errorf("capture candidate missing")
	}
	a.candidate = value.CandidateCommit
	if value.Synced != nil {
		if value.Synced.Candidate != a.candidate || len(value.Synced.Base) != 40 {
			return fmt.Errorf("capture synced result invalid")
		}
		a.base = value.Synced.Base
	}
	return nil
}

// The model can finish the merge itself; an unchanged submit still uses HEAD
// but only after the staged marker check.
func (e *Engine) captureConflictHead(ctx context.Context, a *attemptState, cause error) (bool, error) {
	if !errors.Is(cause, gitops.ErrNothingToCommit) || a.conflictTree == nil {
		return false, nil
	}
	repo, err := gitops.Open(ctx, e.deps.ProjectPath, a.branch)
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

func (e *Engine) adoptConflictCommit(ctx context.Context, a *attemptState, repo *gitops.Repo, head string, next mergedNext) error {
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
	// A continued implement must still submit; edits above a finished merge need
	// capture. Only an engine merge completed before any request can skip it.
	if a.continuedFrom != 0 || next.Kind == "conflict_unresolved" {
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
