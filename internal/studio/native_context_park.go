package studio

import (
	"context"
	"errors"
	"time"
)

// A controlled park requires a Store-issued proof for this exact attempted
// request. An arbitrary dispatch-port error is never no-send evidence.
func (e *AgentExecutor) parkNativeContext(ctx context.Context, c LoopCommand, input InvocationRequest, dispatchErr error, r *LoopResult) error {
	var parked *codexContextPark
	if !errors.As(dispatchErr, &parked) {
		return dispatchErr
	}
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	v, err := e.store.ContextView(persist, c.Lane, c.Run, parked.view)
	if err != nil {
		return err
	}
	_, digest, err := CanonicalInvocationRequest(input)
	if err != nil || v.Rejected == nil || v.CommonDigest == nil || *v.CommonDigest != digest {
		return ErrConflict
	}
	var head string
	if err = e.store.db.QueryRowContext(persist, `SELECT view_id FROM studio_context_heads WHERE run_id=?`, c.Run).Scan(&head); err != nil || head != v.ID {
		return ErrConflict
	}
	// Includes actual unresolved Tool effects, pending HTTP intents and every
	// settlement list, not just the known no-send status of the rejected turn.
	stopped, err := e.store.nativeBudgetStop(persist, c, r)
	if err != nil {
		return err
	}
	signal := v.Reason
	if stopped {
		// No-send evidence does not supersede the settled lifetime budget.
		signal = r.Budget.Reason
	} else {
		r.Outcome = v.Reason
	}
	r.ContextView = v.ID
	if r.Progress.Signal == signal && r.Progress.ContextView == v.ID {
		return nil
	}
	r.Progress.Step++
	r.Progress.ContextView, r.Progress.Invocation = v.ID, input.ID
	r.Progress.Action, r.Progress.Signal = "suspend", signal
	if err = e.store.saveProgress(persist, c.Lane, c.Run, r.Progress); err != nil {
		return err
	}
	return nil
}

// Final elapsed accounting can change the budget reason after an active park
// saved its checkpoint. Append the corrected observation before sealing the
// terminal so normal reopen matching sees the same reason. Step-zero preparation
// has no work checkpoint to replace and retains its existing completion path.
func (e *AgentExecutor) alignNativeParkCheckpoint(ctx context.Context, c LoopCommand, r *LoopResult) error {
	if r.Progress.Step == 0 || r.Progress.Action != "suspend" || r.Progress.Signal == r.Budget.Reason {
		return nil
	}
	v, err := e.store.ContextView(ctx, c.Lane, c.Run, r.ContextView)
	if err != nil {
		return err
	}
	if v.Rejected == nil || v.Rejected.Preparation || v.Invocation == nil {
		return ErrConflict
	}
	return e.parkNativeContext(ctx, c, *v.Invocation, &codexContextPark{view: v.ID}, r)
}
