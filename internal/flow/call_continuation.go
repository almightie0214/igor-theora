package flow

import (
	"context"
	"database/sql"
)

// Only trusted composition supplies Studio meter facts. Flow independently
// verifies its original reservation, current claim and unresolved call ledger.
type CallContinuationCommand struct {
	Current        ReserveCallCommand
	Previous       CallReservationReceipt
	UsageSettled   bool
	QuotaAvailable bool
}

func (r Root) AuthorizeCallContinuation(ctx context.Context, c CallContinuationCommand) error {
	if r.store == nil {
		return ErrRuntimeUnavailable
	}
	if !c.UsageSettled || !c.QuotaAvailable {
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
		unresolved, err := unresolvedCalls(ctx, tx, c.Current.Project, c.Current.RunID)
		if err != nil {
			return err
		}
		if unresolved {
			return ErrCallSettlement
		}
		if c.Current.AgentRun == c.Previous.Binding.AgentRun && c.Current.Invocation == c.Previous.Binding.Invocation {
			return ErrCallSettlement
		}
		return nil
	})
}
