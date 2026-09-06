package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// Only a trusted, durable no-reservation receipt permits a fresh capacity query.
// A missing receipt can mean Flow committed before Studio crashed: replay first.
func validateSelectionAttempt(ctx context.Context, tx *sql.Tx, c SelectionCommand) error {
	var request, receipt []byte
	var attempt uint32
	err := tx.QueryRowContext(ctx, `SELECT s.request,r.receipt,s.attempt FROM studio_selections s LEFT JOIN studio_selection_reservations r ON r.selection=s.id WHERE s.invocation=? OR s.dispatch=? ORDER BY s.attempt DESC LIMIT 1`, c.Invocation, c.Dispatch).Scan(&request, &receipt, &attempt)
	if errors.Is(err, sql.ErrNoRows) {
		if c.Attempt != 0 {
			return ErrConflict
		}
		return nil
	}
	if err != nil {
		return err
	}
	var previous SelectionCommand
	if err = json.Unmarshal(request, &previous); err != nil {
		return err
	}
	previous.Attempt = c.Attempt
	if previous != c || c.Attempt == 0 || attempt != c.Attempt-1 || len(receipt) == 0 {
		return ErrConflict
	}
	var result ReservationResult
	if err = json.Unmarshal(receipt, &result); err != nil {
		return err
	}
	if result.ReservationID != "" || result.Reason != "capacity_wait" {
		return ErrConflict
	}
	return nil
}
