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
	if _, err = e.store.nativeBudgetStop(ctx, c, &r); err != nil {
		return r, err
	}
	r.ContextView, r.Outcome = v.ID, v.Reason
	r.Progress = newProgressTracker(c.Progress, v.ID).checkpoint
	r.Progress.Action, r.Progress.Signal = "suspend", v.Reason
	if err = e.store.saveProgress(ctx, c.Lane, c.Run, r.Progress); err != nil {
		return r, err
	}
	err = e.finishNativeLoop(ctx, c, &r)
	return r, err
}
