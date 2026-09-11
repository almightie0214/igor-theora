package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"
)

// This trusted producer input requires independently verified provider termination
// AND measured usage. Neither HTTP status nor a diagnostic can construct it.
// It is not exposed as a model Tool or a caller-writable Local API payload.
type QuotaSettlementObservation struct {
	Lane              LaneRef
	Run               AgentRunID
	Dispatch          string
	RequestDigest     [32]byte
	EvidenceReference string
	Source            string
	ObservedAt        time.Time
	ReceiptDigest     [32]byte
	Effect            string
	Usage             InvocationUsage
}

func (e *CodexExecutor) ReconcileQuota(ctx context.Context, c QuotaSettlementObservation) error {
	if e.port.ReconcileQuota == nil {
		return ErrUnavailable
	}
	out, err := e.store.recordQuotaSettlement(ctx, c)
	if err != nil {
		return err
	}
	return e.settleQuotaObservation(ctx, out.Reservation, c)
}
func (e *CodexExecutor) settleQuotaObservation(ctx context.Context, reservation ReservationResult, c QuotaSettlementObservation) error {
	if e.port.ReconcileQuota == nil {
		return ErrUnavailable
	}
	if err := e.port.ReconcileQuota(ctx, reservation, c); err != nil {
		return err
	}
	return e.store.confirmQuotaSettlement(ctx, c)
}
func (s *Store) recordQuotaSettlement(ctx context.Context, c QuotaSettlementObservation) (out DispatchEvidence, err error) {
	if err := validateQuotaSettlement(c); err != nil {
		return out, err
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return out, err
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if err := checkRun(ctx, tx, c.Lane, c.Run); err != nil {
			return err
		}
		if err := quotaSettlementTarget(ctx, tx, c, &out); err != nil {
			return err
		}
		var old []byte
		err := tx.QueryRowContext(ctx, `SELECT observation FROM studio_quota_settlements WHERE dispatch=?`, c.Dispatch).Scan(&old)
		if err == nil {
			if !bytes.Equal(old, raw) {
				return ErrConflict
			}
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO studio_quota_settlements VALUES(?,?,?)`, c.Dispatch, c.Run, raw); err != nil {
			return err
		}
		if err := projectQuotaSettlement(ctx, tx, c, out); err != nil {
			return err
		}
		_, err = appendEvidenceTx(ctx, tx, EvidenceCommand{Run: c.Run, Command: "quota-settlement/" + c.Dispatch, Kind: "quota_settlement", Invocation: out.Reservation.Binding.Invocation, Reference: c.EvidenceReference, Digest: sha256.Sum256(raw)})
		return err
	})
	return
}
func quotaSettlementTarget(ctx context.Context, tx *sql.Tx, c QuotaSettlementObservation, out *DispatchEvidence) error {
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT r.evidence FROM studio_http_responses r JOIN studio_http_intents i ON i.dispatch=r.dispatch WHERE r.dispatch=? AND i.run_id=?`, c.Dispatch, c.Run).Scan(&raw); err != nil {
		return err
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return err
	}
	if !quotaDispatch(*out) || out.OAuth.NoDispatch || out.RequestDigest != c.RequestDigest {
		return ErrConflict
	}
	return nil
}
func projectQuotaSettlement(ctx context.Context, tx *sql.Tx, c QuotaSettlementObservation, out DispatchEvidence) error {
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT summary FROM studio_budget_accounts WHERE head=?`, c.Run).Scan(&raw); err != nil {
		return err
	}
	var b BudgetSummary
	if err := json.Unmarshal(raw, &b); err != nil {
		return err
	}
	if err := b.settleInvocationMeter(InvocationMeterReceipt{Invocation: out.OAuth.Request.ID, Scope: out.OAuth.Request.Scope, Usage: c.Usage}); err != nil {
		return err
	}
	b.UnsettledEffects = slices.DeleteFunc(b.UnsettledEffects, func(id string) bool { return id == c.Dispatch })
	if !slices.Contains(b.SettlementUnsettled, c.Dispatch) {
		b.SettlementUnsettled = append(b.SettlementUnsettled, c.Dispatch)
	}
	return saveBudget(ctx, tx, c.Run, &b)
}
func (s *Store) quotaSettlement(ctx context.Context, run AgentRunID, dispatch string) (out QuotaSettlementObservation, err error) {
	var raw []byte
	err = s.db.QueryRowContext(ctx, `SELECT observation FROM studio_quota_settlements WHERE run_id=? AND dispatch=?`, run, dispatch).Scan(&raw)
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	return
}
func (s *Store) confirmQuotaSettlement(ctx context.Context, c QuotaSettlementObservation) error {
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		var raw []byte
		if err := tx.QueryRowContext(ctx, `SELECT summary FROM studio_budget_accounts WHERE head=?`, c.Run).Scan(&raw); err != nil {
			return err
		}
		var b BudgetSummary
		if err := json.Unmarshal(raw, &b); err != nil {
			return err
		}
		b.SettlementUnsettled = slices.DeleteFunc(b.SettlementUnsettled, func(id string) bool { return id == c.Dispatch })
		return saveBudget(ctx, tx, c.Run, &b)
	})
	if err == nil {
		s.signalAvailability()
	}
	return err
}

func validateQuotaSettlement(c QuotaSettlementObservation) error {
	if !validKey(c.EvidenceReference) || c.Source != "provider_receipt" || c.ReceiptDigest == ([32]byte{}) || c.Effect != "ended" || c.ObservedAt.IsZero() || c.ObservedAt.After(time.Now()) {
		return ErrConflict
	}
	if c.Usage.Input.Value == nil || c.Usage.Output.Value == nil || c.Usage.Input.Inclusion == "unknown" || c.Usage.Output.Inclusion == "unknown" {
		return ErrConflict
	}
	return validateInvocationUsage(c.Usage)
}
