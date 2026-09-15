package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

var ErrCallSettlement = errors.New("call settlement requires trusted termination evidence")

type CallOutcome string
type CallState string

const (
	CallTerminated    CallOutcome = "terminated"
	CallNotDispatched CallOutcome = "not_dispatched"
	CallEffectUnknown CallOutcome = "effect_unknown"
	CallAbandoned     CallOutcome = "abandoned"
	CallQuarantined   CallState   = "quarantined"
	CallReleased      CallState   = "released"
)

// EvidenceRef references durable normalized adapter evidence, never raw model
// assertions. Reservation includes the exact immutable origin and route binding.
type SettleCallCommand struct {
	CommandID   string
	Reservation CallReservationReceipt
	Outcome     CallOutcome
	EvidenceRef string
}
type CallSettlementReceipt struct {
	ReservationID string
	State         CallState
	EvidenceRef   string
	Outcome       CallOutcome
	Reconciled    bool
	Replayed      bool
}

// SettleCall is a trusted executor boundary, not a user/Tool API. Timeout and
// lost streams initially use CallEffectUnknown. Trusted Studio may abandon a
// closed model transport: this releases local capacity, not remote usage evidence.
func (r Root) SettleCall(ctx context.Context, c SettleCallCommand) (CallSettlementReceipt, error) {
	return r.settleCall(ctx, c, false)
}

// ReconcileCall is exclusively for trusted server reconciliation after checking
// remote effect evidence. It works after restart against the OLD exact binding,
// not the current runtime epoch. It never resumes a NodeRun or authorizes replay.
func (r Root) ReconcileCall(ctx context.Context, c SettleCallCommand) (CallSettlementReceipt, error) {
	return r.settleCall(ctx, c, true)
}

func (r Root) settleCall(ctx context.Context, c SettleCallCommand, reconcile bool) (CallSettlementReceipt, error) {
	var out CallSettlementReceipt
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	b := c.Reservation.Binding
	if err := validateCallSettlement(c); err != nil {
		return out, err
	}
	c.Reservation.Replayed = false
	digest := commandDigest("settle_call", struct {
		Command   SettleCallCommand
		Reconcile bool
	}{c, reconcile})
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	err := r.store.write(ctx, func(tx *sql.Tx) error {
		found, err := loadCommandReceipt(ctx, tx, b.Project, c.CommandID, digest, &out)
		if err != nil {
			return err
		}
		if found {
			out.Replayed = true
			return nil
		}
		state, err := callSettlementTarget(ctx, tx, c.Reservation)
		if err != nil {
			return err
		}
		target := CallReleased
		if c.Outcome == CallEffectUnknown {
			target = CallQuarantined
		}
		if state == CallReleased && target != CallReleased {
			return ErrCallSettlement
		}
		if state == CallQuarantined && target == CallReleased && !reconcile {
			return ErrCallSettlement
		}
		out = CallSettlementReceipt{ReservationID: c.Reservation.ReservationID, State: target, EvidenceRef: c.EvidenceRef, Outcome: c.Outcome, Reconciled: reconcile}
		if _, err = tx.ExecContext(ctx, "INSERT INTO flow_call_states VALUES(?,?) ON CONFLICT(reservation_id) DO UPDATE SET state=excluded.state", out.ReservationID, target); err != nil {
			return err
		}
		if target == CallReleased {
			if _, err = tx.ExecContext(ctx, "DELETE FROM flow_call_holds WHERE reservation_id=?", out.ReservationID); err != nil {
				return err
			}
		}
		return persistCommand(ctx, tx, b.Project, c.CommandID, b.Invocation, b.RunID, digest, out)
	})
	if err != nil {
		return CallSettlementReceipt{}, err
	}
	return out, nil
}

func validateCallSettlement(c SettleCallCommand) error {
	if err := validateCommandIdentity(c.Reservation.Binding.Project, c.CommandID); err != nil {
		return err
	}
	if !validCallText(c.Reservation.ReservationID) || !validCallText(c.EvidenceRef) {
		return ErrCallSettlement
	}
	if c.Outcome != CallTerminated && c.Outcome != CallNotDispatched && c.Outcome != CallEffectUnknown && c.Outcome != CallAbandoned {
		return ErrCallSettlement
	}
	return nil
}

// A NodeRun result cannot erase an outstanding invocation merely by declaring
// its own effects settled. Unknown results preserve both independent fences.
func settleRunCalls(ctx context.Context, tx *sql.Tx, c SettleCommand) error {
	unresolved, err := unresolvedCalls(ctx, tx, c.Project, c.RunID)
	if err != nil {
		return err
	}
	if unresolved && c.EffectState != "unknown" {
		return ErrCallSettlement
	}
	return quarantineRunCalls(ctx, tx, c.Project, c.RunID)
}

func callSettlementTarget(ctx context.Context, tx *sql.Tx, receipt CallReservationReceipt) (CallState, error) {
	var data []byte
	var state CallState
	err := tx.QueryRowContext(ctx, `SELECT r.binding,COALESCE(s.state,'active') FROM flow_call_reservations r
 LEFT JOIN flow_call_states s ON s.reservation_id=r.id WHERE r.id=?`, receipt.ReservationID).Scan(&data, &state)
	if errors.Is(err, sql.ErrNoRows) {
		return state, ErrStaleRun
	}
	if err != nil {
		return state, err
	}
	var binding ReserveCallCommand
	if err = json.Unmarshal(data, &binding); err != nil {
		return state, err
	}
	if binding != receipt.Binding || receipt.Reason != "" {
		return state, ErrStaleRun
	}
	return state, nil
}

func unresolvedCalls(ctx context.Context, tx *sql.Tx, project ProjectKey, run string) (bool, error) {
	var count int
	err := tx.QueryRowContext(ctx, `SELECT count(*) FROM flow_call_reservations r
 WHERE r.project=? AND r.run_id=? AND EXISTS(SELECT 1 FROM flow_call_holds h WHERE h.reservation_id=r.id)`, project, run).Scan(&count)
	return count > 0, err
}

func quarantineRunCalls(ctx context.Context, tx *sql.Tx, project ProjectKey, run string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO flow_call_states(reservation_id,state)
 SELECT r.id,'quarantined' FROM flow_call_reservations r WHERE r.project=? AND r.run_id=?
 AND EXISTS(SELECT 1 FROM flow_call_holds h WHERE h.reservation_id=r.id)
 ON CONFLICT(reservation_id) DO UPDATE SET state='quarantined'`, project, run)
	return err
}
