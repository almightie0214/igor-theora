package studio

import (
	"context"
	"fmt"
)

func (e *AgentExecutor) completeCodexPreparation(ctx context.Context, c LoopCommand, r LoopResult, v ContextView) (LoopResult, error) {
	if !c.CodexComposition || v.State != "parked" {
		return r, ErrConflict
	}
	if c.NativeRequestDigest != "" && (v.CommonDigest == nil || fmt.Sprintf("%x", *v.CommonDigest) != c.NativeRequestDigest) {
		return r, ErrConflict
	}
	head, err := e.store.ContextHead(ctx, c.Lane, c.Run)
	if err != nil || head.ID != v.ID {
		return r, ErrConflict
	}
	stopped, err := e.store.nativeBudgetStop(ctx, c, &r)
	if err != nil {
		return r, err
	}
	r.ContextView = v.ID
	signal := v.Reason
	if stopped {
		// The no-send view proves reservation disposition; it does not
		// replace the independently established lifetime-budget outcome.
		signal = r.Budget.Reason
	} else {
		r.Outcome = v.Reason
	}
	r.Progress = newProgressTracker(c.Progress, v.ID).checkpoint
	r.Progress.Action, r.Progress.Signal = "suspend", signal
	if err = e.store.saveProgress(ctx, c.Lane, c.Run, r.Progress); err != nil {
		return r, err
	}
	err = e.finishNativeLoop(ctx, c, &r)
	return r, err
}

func contextParkTerminalMatches(r LoopResult, v ContextView) bool {
	if r.ContextView != v.ID {
		return false
	}
	if r.Outcome == v.Reason {
		return true
	}
	return v.Rejected.Preparation && r.Outcome == "budget_exhausted" && r.Budget != nil
}
