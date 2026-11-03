package engine

import (
	"context"
	"fmt"
	"slices"
)

type syncedTree struct {
	Base      string `json:"base"`
	Candidate string `json:"candidate"`
}

func (e *Engine) capture(ctx context.Context, a *attemptState) error {
	e.recordRelevantUsed(ctx, a)
	if err := e.captureCandidate(ctx, a); err != nil {
		return err
	}
	if unchangedMergedCapture(a) {
		return nil
	}
	head, err := e.attemptHead(ctx, a)
	if err != nil {
		return err
	}
	if head == a.base {
		return nil
	}
	return e.finishCaptureSync(ctx, a, head)
}

// The capture candidate is merged with a moved integration head before gate and review see it.
func (e *Engine) finishCaptureSync(ctx context.Context, a *attemptState, to string) error {
	repo, err := e.repo(ctx, a.branch)
	if err != nil {
		return err
	}
	from, candidate := a.base, a.candidate
	head, err := repo.WorktreeHead(ctx, a.worktree)
	if err != nil {
		return err
	}
	if head != candidate {
		return e.acceptSyncedCapture(ctx, a, repo, head, to)
	}
	files, err := mergeCaptureHead(ctx, repo, a, to)
	if err != nil {
		return err
	}
	if len(files) != 0 || repo.PendingMerge(ctx, a.worktree) {
		// Keep the old base and C even at the cap, for abort/salvage/next prepare.
		a.conflictTree = &mergedTree{Next: mergedNext{Base: to, PreviousBase: from, PreviousCandidate: candidate}, Round: a.round}
		return e.openConflict(ctx, a, to, files, nil)
	}
	head, err = repo.WorktreeHead(ctx, a.worktree)
	if err != nil {
		return err
	}
	e.applySyncedCapture(a, to, head)
	return nil
}

func (e *Engine) acceptSyncedCapture(ctx context.Context, a *attemptState, repo Git, head, to string) error {
	parents, err := repo.CommitParents(ctx, head)
	if err == nil && !slices.Equal(parents, []string{a.candidate, to}) {
		err = fmt.Errorf("capture sync HEAD does not match %s and %s", shortID(a.candidate), shortID(to))
	}
	if err == nil {
		var dirty bool
		dirty, err = repo.Dirty(ctx, a.worktree)
		if err == nil && dirty {
			err = fmt.Errorf("capture sync tree not clean")
		}
	}
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return err
	}
	e.applySyncedCapture(a, to, head)
	return nil
}

func mergeCaptureHead(ctx context.Context, repo Git, a *attemptState, head string) ([]string, error) {
	if repo.PendingMerge(ctx, a.worktree) {
		return repo.ConflictFiles(ctx, a.worktree)
	}
	return repo.MergeHead(ctx, a.worktree, head)
}

func (e *Engine) applySyncedCapture(a *attemptState, base, candidate string) {
	a.base, a.candidate = base, candidate
	a.packet.BaseCommit = base
	a.result = map[string]any{"candidate_commit": candidate, "synced": syncedTree{Base: base, Candidate: candidate}}
}
