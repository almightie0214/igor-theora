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

// CallConfirmation is produced only after an adapter independently verifies a
// provider receipt. It is neither a model Tool nor a caller-writable API input.
type CallConfirmation struct {
	Lane                      LaneRef
	Run                       AgentRunID
	Dispatch, RecordID        string
	RequestDigest             [32]byte
	EvidenceReference, Source string
	ObservedAt                time.Time
	ReceiptDigest             [32]byte
	Effect                    string
	Usage                     InvocationUsage
}

func (e *CodexExecutor) ConfirmCall(ctx context.Context, c CallConfirmation) error {
	if err := e.store.recordCallConfirmation(ctx, c); err != nil {
		return err
	}
	defer e.store.signalAvailability()
	return e.drainSettlement(ctx, c.Run, c.Dispatch)
}

func (s *Store) recordCallConfirmation(ctx context.Context, c CallConfirmation) error {
	if err := validateCallConfirmation(c); err != nil {
		return err
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	target, _, err := s.dispatchEvidence(ctx, c.Lane, c.Run, c.Dispatch)
	if err != nil {
		return err
	}
	prepared, err := prepareRunLogUpdate(c.Run, c.Dispatch, publicRunLogUpdate("record/"+c.Dispatch+"/"+c.RecordID, target.Reservation.Binding.Invocation, "record", c.Dispatch+"/"+c.RecordID, "call_confirmation", "", c.Effect))
	if err != nil {
		return err
	}
	var publication runLogCommit
	return s.transactionAfterCommit(ctx, func(tx *sql.Tx) error {
		if err := checkRun(ctx, tx, c.Lane, c.Run); err != nil {
			return err
		}
		out, err := confirmationTarget(ctx, tx, c)
		if err != nil {
			return err
		}
		var old []byte
		err = tx.QueryRowContext(ctx, `SELECT evidence FROM studio_http_responses WHERE dispatch=? AND record_id=?`, c.Dispatch, c.RecordID).Scan(&old)
		if err == nil {
			if !bytes.Equal(old, raw) {
				return ErrConflict
			}
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err := projectCallConfirmation(ctx, tx, c, out); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO studio_http_responses(dispatch,record_id,sequence,kind,evidence,digest) SELECT ?,?,COALESCE(MAX(sequence),0)+1,'confirmation',?,? FROM studio_http_responses WHERE dispatch=?`, c.Dispatch, c.RecordID, raw, responseDigest(raw), c.Dispatch)
		if err != nil {
			return err
		}
		_, err = appendEvidenceTx(ctx, tx, EvidenceCommand{Run: c.Run, Command: "call-confirmation/" + c.Dispatch + "/" + c.RecordID, Kind: "call_confirmation", Invocation: out.Reservation.Binding.Invocation, Reference: "studio-response:" + c.Dispatch + "/" + c.RecordID, Digest: sha256.Sum256(raw)})
		if err != nil {
			return err
		}
		return publication.appendPreparedTx(ctx, tx, prepared)
	}, func() { publication.publishLocked(s) })
}

func confirmationTarget(ctx context.Context, tx *sql.Tx, c CallConfirmation) (out DispatchEvidence, err error) {
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(r.evidence,i.evidence) FROM studio_http_intents i LEFT JOIN studio_http_responses r ON r.dispatch=i.dispatch AND r.kind='response' WHERE i.dispatch=? AND i.run_id=?`, c.Dispatch, c.Run).Scan(&raw)
	if err != nil {
		return
	}
	if err = json.Unmarshal(raw, &out); err != nil {
		return
	}
	if out.OAuth == nil || out.RequestDigest != c.RequestDigest {
		return out, ErrConflict
	}
	return
}

func projectCallConfirmation(ctx context.Context, tx *sql.Tx, c CallConfirmation, out DispatchEvidence) error {
	head, b, err := loadCallBudget(ctx, tx, c.Run)
	if err != nil {
		return err
	}
	if err := mergeConfirmedEffect(&b, out, c); err != nil {
		return err
	}
	if b.callOutcome(out) == "not_dispatched" {
		if err := validateUnsentUsage(c.Usage); err != nil {
			return err
		}
	} else {
		r := InvocationMeterReceipt{Invocation: out.OAuth.Request.ID, Scope: out.OAuth.Request.Scope, Usage: out.OAuth.Result.Usage}
		if out.OAuth.Request.OutputContract == "token_assessment" {
			r.Purpose = "token_supervision"
		}
		found := slices.ContainsFunc(b.InvocationMeters, func(m InvocationMeterReceipt) bool { return m.Invocation == r.Invocation })
		if !found {
			if err := b.ObserveInvocationMeter(r); err != nil {
				return err
			}
			b.Steps++
		}
		r.Usage = c.Usage
		if err := b.settleInvocationMeter(r); err != nil {
			return err
		}
	}
	return saveBudget(ctx, tx, head, &b)
}

func mergeConfirmedEffect(b *BudgetSummary, out DispatchEvidence, c CallConfirmation) error {
	if c.Effect == "not_dispatched" && out.Status != 0 {
		return ErrConflict
	}
	previous := responseOutcome(out)
	for _, a := range b.SettlementActions {
		if a.Reservation.ReservationID == out.Reservation.ReservationID {
			previous = a.Outcome
		}
	}
	if c.Effect == "" || c.Effect == "unknown" {
		return nil
	}
	next := "terminated"
	if c.Effect == "not_dispatched" {
		next = c.Effect
	}
	if previous != "effect_unknown" && previous != "abandoned" && previous != next {
		return ErrConflict
	}
	b.UnsettledEffects = slices.DeleteFunc(b.UnsettledEffects, func(id string) bool { return id == c.Dispatch })
	if previous != next {
		b.appendSettlement(out, c.RecordID, next, c.EvidenceReference, true)
	}
	return nil
}

// Confirmed termination is independent of whether the original response was a
// usable model result. A usage-only record never makes an unknown effect ended.
func (s *Store) confirmedCall(ctx context.Context, run AgentRunID, dispatch string) (out CallConfirmation, err error) {
	var raw []byte
	err = s.db.QueryRowContext(ctx, `SELECT r.evidence FROM studio_http_responses r JOIN studio_http_intents i ON i.dispatch=r.dispatch WHERE i.run_id=? AND r.dispatch=? AND r.kind='confirmation' AND json_extract(r.evidence,'$.Effect') IN ('ended','not_dispatched') ORDER BY r.sequence DESC LIMIT 1`, run, dispatch).Scan(&raw)
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	return
}

func validateCallConfirmation(c CallConfirmation) error {
	if !validKey(c.RecordID) || c.RecordID == "response" || !validKey(c.EvidenceReference) || c.Source != "provider_receipt" || c.ReceiptDigest == ([32]byte{}) {
		return ErrConflict
	}
	if c.ObservedAt.IsZero() || c.ObservedAt.After(time.Now()) {
		return ErrConflict
	}
	if !slices.Contains([]string{"", "unknown", "ended", "not_dispatched"}, c.Effect) {
		return ErrConflict
	}
	return validateInvocationUsage(c.Usage)
}

// A late transport result is another observed fact, not permission to overwrite
// already verified no-send/termination evidence or charge a proven unsent call.
func validateOriginalCallFacts(ctx context.Context, tx *sql.Tx, out DispatchEvidence) error {
	if out.OAuth == nil {
		return nil
	}
	records, err := callRecords(ctx, tx, out.Dispatch)
	if err != nil {
		return err
	}
	original := responseOutcome(out)
	for _, record := range records {
		switch record.Effect {
		case "not_dispatched":
			if err := validateUnsentUsage(out.OAuth.Result.Usage); err != nil {
				return err
			}
			if out.Status > 0 || original == "terminated" {
				return ErrConflict
			}
		case "ended":
			if original == "not_dispatched" {
				return ErrConflict
			}
		}
	}
	return nil
}

func validateUnsentUsage(u InvocationUsage) error {
	for _, dimension := range []string{"input", "output", "cache_read", "cache_write", "reasoning"} {
		m := invocationMeasure(u, dimension)
		if m.Value != nil && *m.Value != 0 {
			return ErrConflict
		}
	}
	return nil
}
