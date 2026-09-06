package studio

import (
	"context"
	"errors"
	"time"
)

// A controlled park requires a Store-issued proof for this exact attempted
// request. An arbitrary ErrContextCapacity from a dispatch port is not evidence.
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
	if _, err = e.store.nativeBudgetStop(persist, c, r); err != nil {
		return err
	}
	r.ContextView = v.ID
	if r.Progress.Signal == string(ContextCapacityExceeded) && r.Progress.ContextView == v.ID {
		r.Outcome = string(ContextCapacityExceeded)
		return nil
	}
	r.Progress.Step++
	r.Progress.ContextView, r.Progress.Invocation = v.ID, input.ID
	r.Progress.Action, r.Progress.Signal = "suspend", string(ContextCapacityExceeded)
	if err = e.store.saveProgress(persist, c.Lane, c.Run, r.Progress); err != nil {
		return err
	}
	r.Outcome = string(ContextCapacityExceeded)
	return nil
}
