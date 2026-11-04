package engine

import (
	"context"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/store"
)

// Startup-only routing; after these stages, fix rounds use the ordinary path and fresh run budgets.
func (e *Engine) roundEntry(ctx context.Context, a *attemptState) (string, error) {
	entry := a.entry
	a.entry = ""
	if entry == "" || entry == "implement" {
		if err := e.stage(ctx, a, "implement", func() error { return e.implement(ctx, a) }); err != nil {
			return "", err
		}
		entry = "capture"
	}
	return entry, nil
}

// A round is capture, review and then gate: the review stage runs the candidate-only checks before the reviewer,
// and the project's merge gate runs on a candidate that review passed.
func (e *Engine) roundStages(ctx context.Context, a *attemptState) error {
	entry, err := e.roundEntry(ctx, a)
	if err != nil {
		return err
	}
	if entry == "capture" {
		adopted := a.capturedHead != ""
		skip := false
		if err := e.stage(ctx, a, "capture", func() error {
			if err := e.captureForRound(ctx, a); err != nil {
				return err
			}
			if unchangedMergedCapture(a) && !adopted {
				var err error
				skip, err = e.reviewPassedCandidate(ctx, a, a.mergedTree.PreviousCandidate)
				if err != nil {
					return err
				}
				if skip {
					a.result.(map[string]any)["skipped"] = "checks_review_unchanged_after_merged_gate"
				}
			}
			return nil
		}); err != nil {
			return err
		}
		if skip {
			return nil
		}
		a.mergedGateDue = false
		entry = "review"
	}
	if entry == "gate" {
		return e.roundGate(ctx, a)
	}
	if err := e.stage(ctx, a, "review", func() error { return e.reviewRound(ctx, a) }); err != nil {
		return err
	}
	return e.roundGate(ctx, a)
}

// The candidate checks run in this stage before the model: a failure ends the run as gate_failed without a reviewer,
// and its output reaches the next round the same way a gate failure does.
func (e *Engine) reviewRound(ctx context.Context, a *attemptState) error {
	checks, err := e.runCandidateChecks(ctx, a)
	a.checks = checks
	if err != nil {
		a.gateOutput = checkSummary(checks)
		return err
	}
	return e.review(ctx, a)
}

// Mark the final capture base, including main synchronization, before the capture row closes so review can continue after a process restart.
func (e *Engine) captureForRound(ctx context.Context, a *attemptState) error {
	manifest, root, digest, err := e.freezeAssets(ctx, a)
	if err != nil {
		return err
	}
	a.assetManifest, a.assetRoot, a.assetDigest = manifest, root, digest
	if err := e.capture(ctx, a); err != nil {
		return err
	}
	absent, err := e.gateAbsent(ctx, a.base)
	if err != nil || !absent {
		return err
	}
	switch result := a.result.(type) {
	case map[string]string:
		result["gate"] = "absent"
	case map[string]any:
		result["gate"] = "absent"
	}
	return nil
}

func (e *Engine) roundGate(ctx context.Context, a *attemptState) error {
	absent, err := e.gateAbsent(ctx, a.base)
	if err != nil {
		return err
	}
	a.packet.GateAbsent = absent
	if absent {
		a.gateOutput = ""
		return nil
	}
	return e.stage(ctx, a, "gate", func() error { return e.gate(ctx, a, a.worktree, a.base, false) })
}

// A candidate may be skipped only when its candidate-only checks and its review both passed on that exact
// candidate with the current check inputs and asset snapshot, and the gate already succeeded on it too.
func (e *Engine) reviewPassedCandidate(ctx context.Context, a *attemptState, candidate string) (bool, error) {
	key, err := candidateChecksKey(a)
	if err != nil {
		return false, err
	}
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), &a.task.Attempt)
	if err != nil {
		return false, err
	}
	value, err := reviewEvidence(runs, candidate)
	if err != nil || value == nil {
		return false, err
	}
	if value.Verdict != "pass" || value.Digest != a.assetDigest || value.Checks == nil || value.Checks.ChecksKey != key {
		return false, nil
	}
	if !succeededCandidate(runs, candidate) {
		return false, nil
	}
	a.checks = value.Checks
	return true, nil
}

func (e *Engine) assetReviewPassed(ctx context.Context, a *attemptState, candidate string) (bool, error) {
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), &a.task.Attempt)
	if err != nil {
		return false, err
	}
	value, err := reviewEvidence(runs, candidate)
	if err != nil || value == nil {
		return false, err
	}
	return value.Verdict == "pass" && value.Digest == a.assetDigest, nil
}

// The merged-tree gate runs in the integration worktree, not the Task's.
func integrationGate(run store.Run) bool {
	return run.Stage == "gate" && filepath.Base(run.Worktree) == "integration"
}
