package flow

import (
	"context"
	"database/sql"
	"encoding/json"
)

// Only trusted composition supplies Studio meter facts. Flow independently
// verifies its original reservation, current claim and unresolved call ledger;
// Studio keeps candidate quota eligibility outside this authority check.
type CallContinuationCommand struct {
	Current      ReserveCallCommand
	Previous     CallReservationReceipt
	UsageSettled bool
}

func (r Root) AuthorizeCallContinuation(ctx context.Context, c CallContinuationCommand) error {
	if r.store == nil {
		return ErrRuntimeUnavailable
	}
	if !c.UsageSettled {
		return ErrCallSettlement
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	return r.store.write(ctx, func(tx *sql.Tx) error {
		if err := r.store.validateCallOrigin(ctx, tx, c.Current); err != nil {
			return err
		}
		state, err := callSettlementTarget(ctx, tx, c.Previous)
		if err != nil {
			return err
		}
		if state != CallReleased {
			return ErrCallSettlement
		}
		if err := continuationCallsSettled(ctx, tx, c.Current); err != nil {
			return err
		}
		if c.Current.AgentRun == c.Previous.Binding.AgentRun && c.Current.Invocation == c.Previous.Binding.Invocation {
			return ErrCallSettlement
		}
		return nil
	})
}

// Before Reserve there is no current hold. At dispatch revalidation, only the
// exact current active reservation may remain; every earlier hold must be settled.
func continuationCallsSettled(ctx context.Context, tx *sql.Tx, current ReserveCallCommand) error {
	rows, err := tx.QueryContext(ctx, `SELECT r.binding,COALESCE(s.state,'active') FROM flow_call_reservations r LEFT JOIN flow_call_states s ON s.reservation_id=r.id WHERE r.project=? AND r.run_id=? AND EXISTS(SELECT 1 FROM flow_call_holds h WHERE h.reservation_id=r.id)`, current.Project, current.RunID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		var state string
		if err := rows.Scan(&raw, &state); err != nil {
			return err
		}
		var binding ReserveCallCommand
		if err := json.Unmarshal(raw, &binding); err != nil {
			return err
		}
		binding.CommandID = current.CommandID
		// Current ownership was checked above; the reservation keeps its origin
		// across takeover. Compare the call identity, not the retired owner token.
		if binding.Epoch > current.Epoch {
			return ErrCallSettlement
		}
		binding.Epoch, binding.ClaimToken = current.Epoch, current.ClaimToken
		if binding != current || state != "active" {
			return ErrCallSettlement
		}
	}
	return rows.Err()
}
