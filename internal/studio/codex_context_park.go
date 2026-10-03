package studio

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"
)

// ContextRejection is an immutable, locally proven no-send receipt. It has no
// HTTP intent and cannot be mistaken for an unknown transport outcome.
type ContextRejection struct {
	Preparation bool `json:",omitempty"`
	Selection   bool `json:",omitempty"`
	Dispatch    string
	Operation   CallOperation
	Grant       GrantBinding
}

// Only the Store constructs this proof after committing the rejected view.
type codexContextPark struct{ view, reason string }

func (p *codexContextPark) Error() string {
	if p.reason != "" {
		return "parked: " + p.reason
	}
	return "parked: context_capacity_exceeded"
}
func (p *codexContextPark) Unwrap() error {
	if p.reason != "" {
		return ErrUnavailable
	}
	return ErrContextCapacity
}

func recordCodexContextPark(ctx context.Context, tx *sql.Tx, c CodexDispatchCommand, wire EncodedInvocation, out DispatchEvidence, binding GrantBinding) (string, error) {
	if err := validateCodexContextRequest(ctx, tx, c); err != nil {
		return "", err
	}
	v, err := loadContextView(ctx, tx, c.Run, c.ContextView)
	if err != nil {
		return "", err
	}
	return saveCodexContextPark(ctx, tx, &v, c, wire, out, binding)
}

func saveCodexContextPark(ctx context.Context, tx *sql.Tx, v *ContextView, c CodexDispatchCommand, wire EncodedInvocation, out DispatchEvidence, binding GrantBinding) (string, error) {
	if err := saveCallNoSendTx(ctx, tx, out.Operation); err != nil {
		return "", err
	}
	previous := v.ID
	v.Previous, v.ID = v.ID, ""
	v.Mappings = slices.Clone(c.Mappings)
	v.Invocation = &c.Request
	v.CommonDigest, v.EnvelopeDigest = &wire.CommonDigest, wire.WireDigest
	v.Observation = out.Context
	v.Rejected = &ContextRejection{Dispatch: out.Operation.Binding.Dispatch, Operation: out.Operation, Grant: binding}
	parkContext(v, string(ContextCapacityExceeded), "reduce retireable history relative to this rejected view; preserve protected authority and receipts")
	if err := saveContextView(ctx, tx, v); err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE studio_context_heads SET view_id=? WHERE run_id=? AND view_id=?`, v.ID, c.Run, previous); err != nil {
		return "", err
	}
	// Flow settlement is separate. Until it succeeds, the budget handoff is fenced.
	if err := saveInvocationMeter(ctx, tx, contextRejectionEvidence(*v), "context/"+v.ID, "studio-context:"+v.ID); err != nil {
		return "", err
	}
	return v.ID, nil
}

func contextRejectionEvidence(v ContextView) DispatchEvidence {
	r := v.Rejected
	var request InvocationRequest
	var digest [32]byte
	if v.Invocation != nil {
		request = *v.Invocation
	}
	if v.CommonDigest != nil {
		digest = *v.CommonDigest
	}
	return DispatchEvidence{Dispatch: r.Dispatch, Operation: r.Operation, RequestDigest: v.EnvelopeDigest, Context: v.Observation, Binding: contextBinding(v),
		OAuth:      &OAuthDispatchEvidence{Grant: r.Grant, WireDigest: v.EnvelopeDigest},
		Invocation: &InvocationDispatchEvidence{CommonDigest: digest, Request: request, NoDispatch: true}}
}

// SettleContextPark replays only the immutable local no-send receipt, including
// after a crash. It never dispatches, changes context, or erases prior unknowns.
func (e *CodexExecutor) SettleContextPark(ctx context.Context, lane LaneRef, run AgentRunID, view string) error {
	v, err := e.store.ContextView(ctx, lane, run, view)
	if err != nil {
		return err
	}
	if v.Rejected == nil || v.Rejected.Operation.OperationID == "" {
		return ErrConflict
	}
	_, err = e.store.CallOperationEvidence(ctx, lane, run, v.Rejected.Dispatch)
	return err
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
