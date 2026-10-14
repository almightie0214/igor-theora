package engine

import "context"

// entry is startup-only routing. Once these stages finish, fix rounds use the
// ordinary implement/capture/gate/review path and fresh run budgets.
func (e *Engine) roundStages(ctx context.Context, a *attemptState) error {
	entry := a.entry
	a.entry = ""
	if entry == "" || entry == "implement" {
		if err := e.stage(ctx, a, "implement", func() error { return e.implement(ctx, a) }); err != nil {
			return err
		}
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

// Mark the final capture base, including any main synchronization, before the
// capture row closes so review can be continued after a process restart.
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
