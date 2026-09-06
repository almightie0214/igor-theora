package studio

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// ContextRejection is an immutable, locally proven no-send receipt. It has no
// HTTP intent and cannot be mistaken for an unknown transport outcome.
type ContextRejection struct {
	Dispatch    string
	Reservation ReservationResult
	Grant       GrantBinding
}

// Only the Store constructs this proof after committing the rejected view.
type codexContextPark struct{ view string }

func (*codexContextPark) Error() string { return "parked: context_capacity_exceeded" }
func (*codexContextPark) Unwrap() error { return ErrContextCapacity }

func recordCodexContextPark(ctx context.Context, tx *sql.Tx, c CodexDispatchCommand, wire CodexEncodedInvocation, out DispatchEvidence, binding GrantBinding) (string, error) {
	if err := validateCodexContextRequest(ctx, tx, c); err != nil {
		return "", err
	}
	v, err := loadContextView(ctx, tx, c.Run, c.ContextView)
	if err != nil {
		return "", err
	}
	v.Previous, v.ID = v.ID, ""
	v.Invocation = &c.Request
	v.CommonDigest, v.EnvelopeDigest = &wire.CommonDigest, wire.WireDigest
	v.Observation = out.Context
	v.Rejected = &ContextRejection{out.Reservation.Binding.Dispatch, out.Reservation, binding}
	parkContext(&v, string(ContextCapacityExceeded), "reduce retireable history relative to this rejected view; preserve protected authority and receipts")
	if err = saveContextView(ctx, tx, &v); err != nil {
		return "", err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE studio_context_heads SET view_id=? WHERE run_id=? AND view_id=?`, v.ID, c.Run, c.ContextView); err != nil {
		return "", err
	}
	// Flow settlement is separate. Until it succeeds, the budget handoff is fenced.
	if err = saveOAuthMeter(ctx, tx, contextRejectionEvidence(v)); err != nil {
		return "", err
	}
	return v.ID, nil
}

func contextRejectionEvidence(v ContextView) DispatchEvidence {
	r := v.Rejected
	return DispatchEvidence{Dispatch: r.Dispatch, Reservation: r.Reservation, RequestDigest: v.EnvelopeDigest, Context: v.Observation,
		Output: ChatOutput{Outcome: ContextCapacityExceeded}, OAuth: &OAuthDispatchEvidence{Grant: r.Grant, CommonDigest: *v.CommonDigest, WireDigest: v.EnvelopeDigest, Request: *v.Invocation, NoDispatch: true}}
}

// SettleContextPark replays only the immutable local no-send receipt, including
// after a crash. It never dispatches, changes context, or erases prior unknowns.
func (e *CodexExecutor) SettleContextPark(ctx context.Context, lane LaneRef, run AgentRunID, view string) error {
	if e.port.Settle == nil {
		return ErrUnavailable
	}
	v, err := e.store.ContextView(ctx, lane, run, view)
	if err != nil {
		return err
	}
	if v.Rejected == nil || v.Invocation == nil || v.CommonDigest == nil {
		return ErrConflict
	}
	return e.settle(ctx, contextRejectionEvidence(v))
}

func (e *CodexExecutor) settleContextParkError(ctx context.Context, c CodexDispatchCommand, err error) error {
	var parked *codexContextPark
	if !errors.As(err, &parked) {
		return err
	}
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if settleErr := e.SettleContextPark(persist, c.Lane, c.Run, parked.view); settleErr != nil {
		return settleErr
	}
	return parked
}
