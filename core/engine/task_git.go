package engine

import (
	"context"

	"github.com/almightie0214/igor-theora/core/gitops"
)

func (e *Engine) sameContent(ctx context.Context, base, commit string) (bool, error) {
	if base == commit {
		return true, nil
	}
	files, err := e.deps.Git.ChangedFiles(ctx, base, commit)
	if err != nil {
		return false, err
	}
	return len(files) == 0, nil
}

// Candidate identity follows the captured worktree, even when the implementer moved HEAD.
func (e *Engine) acceptCaptureHead(ctx context.Context, a *attemptState, head string) error {
	included, err := e.deps.Git.IsAncestor(ctx, a.base, head)
	if err != nil {
		return err
	}
	if !included {
		a.result = map[string]any{"head": head, "base": a.base, "rejected": "head_without_base"}
		return gitops.ErrNothingToCommit
	}
	prior := a.candidate
	ref := prior
	if ref == "" {
		ref = a.base
	}
	same, err := e.sameContent(ctx, ref, head)
	if err != nil {
		return err
	}
	if prior == "" && same && a.assetDigest == "" {
		allowed, err := e.unchangedGoalFix(ctx, a)
		if err != nil {
			return err
		}
		if !allowed {
			return gitops.ErrNothingToCommit
		}
	}
	a.candidate = head
	result := map[string]any{"candidate_commit": head}
	if same {
		result["unchanged"] = true
	}
	a.result = result
	return nil
}
