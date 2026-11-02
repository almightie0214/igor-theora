package engine

import (
	"context"
	"encoding/json"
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

func (e *Engine) roundStages(ctx context.Context, a *attemptState) error {
	entry, err := e.roundEntry(ctx, a)
	if err != nil {
		return err
	}
	if entry == "capture" {
		previous := a.candidate
		adopted := a.capturedHead != ""
		skip := false
		if err := e.stage(ctx, a, "capture", func() error {
			if err := e.captureForRound(ctx, a); err != nil {
				return err
			}
			if unchangedMergedCapture(a) && !adopted {
				var err error
				skip, err = e.candidateChecksPassed(ctx, a, a.mergedTree.PreviousCandidate)
				if err != nil {
					return err
				}
				if skip {
					skip, err = e.assetReviewPassed(ctx, a, a.mergedTree.PreviousCandidate)
					if err != nil {
						return err
					}
				}
				if skip {
					a.result.(map[string]any)["skipped"] = "gate_review_unchanged_after_merged_gate"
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
		entry = "gate"
		if a.fromReview && !adopted && a.candidate == previous {
			passed, err := e.candidatePassed(ctx, a)
			if err != nil {
				return err
			}
			if passed {
				entry = "review"
			}
		}
	}
	if entry == "gate" {
		if err := e.roundGate(ctx, a); err != nil {
			return err
		}
	}
	a.mergedGateDue = false
	return e.stage(ctx, a, "review", func() error { return e.review(ctx, a) })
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

func (e *Engine) assetReviewPassed(ctx context.Context, a *attemptState, candidate string) (bool, error) {
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), &a.task.Attempt)
	if err != nil {
		return false, err
	}
	for i := len(runs) - 1; i >= 0; i-- {
		run := runs[i]
		if run.Stage != "review" || run.Status != "succeeded" || run.CandidateCommit != candidate {
			continue
		}
		var value struct {
			Verdict string `json:"verdict"`
			Digest  string `json:"asset_digest"`
		}
		if err := json.Unmarshal([]byte(run.Result), &value); err != nil {
			return false, err
		}
		return value.Verdict == "pass" && value.Digest == a.assetDigest, nil
	}
	return false, nil
}

// The merged-tree gate runs in the integration worktree, not the Task's.
func integrationGate(run store.Run) bool {
	return run.Stage == "gate" && filepath.Base(run.Worktree) == "integration"
}
