package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"slices"
)

// SettlementAction is an immutable command, stored with the existing budget
// projection. Ack progress belongs to this action, never to its whole dispatch.
type SettlementAction struct {
	ID, RecordID, Outcome, EvidenceRef string
	Reservation                        ReservationResult
	Reconcile                          bool
	Digest                             [32]byte
	Acknowledged                       bool
}

type SettlementAck struct {
	ReservationID, Outcome, EvidenceRef string
	Reconciled                          bool
}

func (a SettlementAction) payloadDigest() [32]byte {
	a.Digest, a.Acknowledged = [32]byte{}, false
	raw, _ := json.Marshal(a)
	return sha256.Sum256(raw)
}

func responseOutcome(out DispatchEvidence) string {
	if out.OAuth.NoDispatch {
		return "not_dispatched"
	}
	if out.OAuth.Result.Terminal.Effect == "ended" {
		return "terminated"
	}
	return "effect_unknown"
}

func (b BudgetSummary) callOutcome(out DispatchEvidence) string {
	for i := len(b.SettlementActions) - 1; i >= 0; i-- {
		if b.SettlementActions[i].Reservation.ReservationID == out.Reservation.ReservationID {
			return b.SettlementActions[i].Outcome
		}
	}
	return responseOutcome(out)
}

func (b *BudgetSummary) appendSettlement(out DispatchEvidence, record, outcome, evidence string, reconcile bool) {
	for i := len(b.SettlementActions) - 1; i >= 0; i-- {
		a := b.SettlementActions[i]
		if a.Reservation.ReservationID != out.Reservation.ReservationID {
			continue
		}
		if a.Outcome == outcome || (a.Outcome != "effect_unknown" && outcome == "effect_unknown") {
			return
		}
	}
	a := SettlementAction{ID: "http-settle/" + out.Dispatch + "/" + record, RecordID: record, Outcome: outcome, EvidenceRef: evidence, Reservation: out.Reservation, Reconcile: reconcile}
	a.Digest = a.payloadDigest()
	b.SettlementActions = append(b.SettlementActions, a)
	if !slices.Contains(b.SettlementUnsettled, out.Dispatch) {
		b.SettlementUnsettled = append(b.SettlementUnsettled, out.Dispatch)
	}
}

func loadRunBudget(ctx context.Context, tx *sql.Tx, run AgentRunID) (b BudgetSummary, err error) {
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT summary FROM studio_budget_accounts WHERE head=?`, run).Scan(&raw)
	if err == nil {
		err = json.Unmarshal(raw, &b)
	}
	return
}

func (s *Store) pendingSettlement(ctx context.Context, run AgentRunID, dispatch string) (a SettlementAction, found bool, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		_, b, err := loadCallBudget(ctx, tx, run)
		if err != nil {
			return err
		}
		for _, item := range b.SettlementActions {
			if item.Reservation.Binding.Dispatch == dispatch && !item.Acknowledged {
				if item.Digest != item.payloadDigest() {
					return ErrConflict
				}
				a, found = item, true
				break
			}
		}
		return nil
	})
	return
}

func (s *Store) acknowledgeSettlement(ctx context.Context, run AgentRunID, a SettlementAction, ack SettlementAck) error {
	if ack != (SettlementAck{a.Reservation.ReservationID, a.Outcome, a.EvidenceRef, a.Reconcile}) {
		return ErrConflict
	}
	return s.transaction(ctx, func(tx *sql.Tx) error {
		head, b, err := loadCallBudget(ctx, tx, run)
		if err != nil {
			return err
		}
		if err := b.acknowledgeAction(a); err != nil {
			return err
		}
		return saveBudget(ctx, tx, head, &b)
	})
}

func (b *BudgetSummary) acknowledgeAction(a SettlementAction) error {
	for i, item := range b.SettlementActions {
		if item.Reservation.ReservationID != a.Reservation.ReservationID {
			continue
		}
		if item.ID == a.ID {
			if item.Digest != a.Digest || a.Digest != a.payloadDigest() {
				return ErrConflict
			}
			b.SettlementActions[i].Acknowledged = true
			b.refreshSettlementPending(a.Reservation.Binding.Dispatch)
			return nil
		}
		if !item.Acknowledged {
			return ErrConflict
		}
	}
	return ErrConflict
}

func (b *BudgetSummary) refreshSettlementPending(dispatch string) {
	for _, item := range b.SettlementActions {
		if item.Reservation.Binding.Dispatch == dispatch && !item.Acknowledged {
			return
		}
	}
	b.SettlementUnsettled = slices.DeleteFunc(b.SettlementUnsettled, func(id string) bool { return id == dispatch })
}

func (e *CodexExecutor) drainSettlement(ctx context.Context, run AgentRunID, dispatch string) error {
	if e.port.ApplyAction == nil {
		return ErrUnavailable
	}
	for {
		a, found, err := e.store.pendingSettlement(ctx, run, dispatch)
		if err != nil || !found {
			return err
		}
		ack, err := e.port.ApplyAction(ctx, a)
		if err != nil {
			return err
		}
		if err := e.store.acknowledgeSettlement(ctx, run, a, ack); err != nil {
			return err
		}
		e.store.signalAvailability()
	}
}

// Confirmation accounting follows the immutable source Run scope while the
// execution head may already belong to an authorized successor.
func loadCallBudget(ctx context.Context, tx *sql.Tx, run AgentRunID) (head AgentRunID, b BudgetSummary, err error) {
	var raw []byte
	if err = tx.QueryRowContext(ctx, `SELECT admission FROM studio_runs WHERE run_id=?`, run).Scan(&raw); err != nil {
		return
	}
	var admission AdmissionSnapshot
	if err = json.Unmarshal(raw, &admission); err != nil {
		return
	}
	identity := budgetIdentity(admission)
	err = tx.QueryRowContext(ctx, `SELECT head,summary FROM studio_budget_accounts WHERE identity=?`, identity).Scan(&head, &raw)
	if err == nil {
		err = json.Unmarshal(raw, &b)
	}
	if err == nil && b.Identity != identity {
		err = ErrConflict
	}
	return
}
