package flow

import (
	"context"
	"database/sql"
)

// ValidateCallDispatch rechecks live authority rather than replaying a reservation
// receipt. A released/quarantined reservation never grants another HTTP send.
func (r Root) ValidateCallDispatch(ctx context.Context, receipt CallReservationReceipt) error {
	if r.store == nil {
		return ErrRuntimeUnavailable
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	return r.store.write(ctx, func(tx *sql.Tx) error {
		if err := r.store.validateCallOrigin(ctx, tx, receipt.Binding); err != nil {
			return err
		}
		state, err := callSettlementTarget(ctx, tx, receipt)
		if err != nil {
			return err
		}
		if state != "active" {
			return ErrCallSettlement
		}
		return nil
	})
}
