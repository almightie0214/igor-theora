package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"slices"
)

func (e *CodexExecutor) settle(ctx context.Context, out DispatchEvidence) (err error) {
	defer func() {
		if err == nil {
			e.store.signalAvailability()
		}
	}()
	if err := e.port.Settle(ctx, out.Reservation, out); err != nil {
		return err
	}
	return e.store.transaction(ctx, func(tx *sql.Tx) error {
		var raw []byte
		run := AgentRunID(out.Reservation.Binding.AgentRun)
		if err := tx.QueryRowContext(ctx, `SELECT summary FROM studio_budget_accounts WHERE head=?`, run).Scan(&raw); err != nil {
			return err
		}
		var summary BudgetSummary
		if err := json.Unmarshal(raw, &summary); err != nil {
			return err
		}
		summary.SettlementUnsettled = slices.DeleteFunc(summary.SettlementUnsettled, func(id string) bool { return id == out.Dispatch })
		return saveBudget(ctx, tx, run, &summary)
	})
}

// Canonical response and its common meter commit atomically. A missing response
// remains an unknown intent and can never authorize replacement HTTP.
func saveOAuthMeter(ctx context.Context, tx *sql.Tx, out DispatchEvidence) error {
	var raw []byte
	run := AgentRunID(out.Reservation.Binding.AgentRun)
	if err := tx.QueryRowContext(ctx, `SELECT summary FROM studio_budget_accounts WHERE head=?`, run).Scan(&raw); err != nil {
		return err
	}
	var summary BudgetSummary
	if err := json.Unmarshal(raw, &summary); err != nil {
		return err
	}
	if out.OAuth.WallMilliseconds > math.MaxUint64-summary.WallMilliseconds {
		summary.WallMilliseconds = math.MaxUint64
	} else {
		summary.WallMilliseconds += out.OAuth.WallMilliseconds
	}
	summary.SettlementUnsettled = append(summary.SettlementUnsettled, out.Dispatch)
	if out.OAuth.NoDispatch {
		return saveBudget(ctx, tx, run, &summary)
	}
	receipt := InvocationMeterReceipt{Invocation: out.OAuth.Request.ID, Scope: out.OAuth.Request.Scope, Usage: out.OAuth.Result.Usage}
	if err := summary.ObserveInvocationMeter(receipt); err != nil {
		return err
	}
	if summary.Steps == math.MaxUint64 {
		return ErrConflict
	}
	summary.Steps++
	if out.OAuth.Result.Terminal.Effect != "ended" {
		summary.UnsettledEffects = append(summary.UnsettledEffects, out.Dispatch)
	}
	if err := saveBudget(ctx, tx, run, &summary); err != nil {
		return err
	}
	raw, err := json.Marshal(receipt)
	if err != nil {
		return err
	}
	return recordDispatchProjection(ctx, tx, out.Reservation.Binding, "usage", EvidenceUsage, raw)
}
