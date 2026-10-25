package engine

import (
	"context"
	"time"
)

// Startup-only routing; after these stages, fix rounds use the ordinary path and fresh run budgets.
func (e *Engine) roundStages(ctx context.Context, a *attemptState) error {
	entry := a.entry
	a.entry = ""
	if entry == "" || entry == "implement" {
		var snapshot *cacheSnapshot
		if err := e.stage(ctx, a, "implement", func() error {
			if err := e.implement(ctx, a); err != nil {
				return err
			}
			var err error
			snapshot, err = e.cacheSnapshot(ctx, a)
			if err != nil {
				e.deps.Logger.Warn("cache snapshot failed", "task", a.task.GoalID+"/"+a.task.ID, "run", a.runID, "stage", a.stage, "error", err)
			}
			return nil
		}); err != nil {
			return err
		}
		end := time.Time{}
		if snapshot != nil {
			end = snapshot.at.Add(cacheRefreshWindow)
		}
		defer e.startCache(ctx, snapshot, end)()
		entry = "capture"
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
				skip, err = e.mergedCandidatePassed(ctx, a)
				if err != nil {
					return err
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
