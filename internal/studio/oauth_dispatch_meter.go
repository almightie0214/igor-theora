package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"slices"
)

// Canonical response and its common meter commit atomically. A missing response
// remains an unknown intent and can never authorize replacement HTTP.
func saveInvocationMeter(ctx context.Context, tx *sql.Tx, out DispatchEvidence, record, reference string) error {
	run := AgentRunID(out.Operation.Binding.AgentRun)
	head, summary, err := loadCallBudget(ctx, tx, run)
	if err != nil {
		return err
	}
	// Closed execution time is already settled, even before a successor claims.
	// Retain late network latency on the original response without recharging it.
	var closed bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM studio_loops WHERE run_id=? AND result IS NOT NULL)`, run).Scan(&closed); err != nil {
		return err
	}
	if !closed {
		summary.WallMilliseconds = saturatedAdd(summary.WallMilliseconds, out.Invocation.WallMilliseconds)
	}
	summary.appendSettlement(out, record, responseOutcome(out), reference, false)
	if summary.callOutcome(out) == "not_dispatched" {
		return saveBudget(ctx, tx, head, &summary)
	}
	receipt := InvocationMeterReceipt{Invocation: out.Invocation.Request.ID, Scope: out.Invocation.Request.Scope, Usage: out.Invocation.Result.Usage}
	if out.Invocation.Request.OutputContract == "token_assessment" {
		receipt.Purpose = "token_supervision"
	}
	found := slices.ContainsFunc(summary.InvocationMeters, func(m InvocationMeterReceipt) bool { return m.Invocation == receipt.Invocation })
	if found {
		if err := summary.settleInvocationMeter(receipt); err != nil {
			return err
		}
	} else if err := summary.ObserveInvocationMeter(receipt); err != nil {
		return err
	}
	if summary.Steps == math.MaxUint64 {
		return ErrConflict
	}
	if !found {
		summary.Steps++
	}
	if summary.callOutcome(out) == "effect_unknown" && !found {
		summary.UnsettledEffects = append(summary.UnsettledEffects, out.Dispatch)
	}
	if err := saveBudget(ctx, tx, head, &summary); err != nil {
		return err
	}
	raw, err := json.Marshal(receipt)
	if err != nil {
		return err
	}
	return recordDispatchProjection(ctx, tx, out.Operation.Binding, "usage", EvidenceUsage, raw)
}
