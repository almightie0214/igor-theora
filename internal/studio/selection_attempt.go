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
	previous.Attempt, previous.Claim = c.Attempt, c.Claim
	if previous != c || c.Attempt == 0 || attempt != c.Attempt-1 || len(receipt) == 0 {
		return ErrConflict
	}
	var result ReservationResult
	if err = json.Unmarshal(receipt, &result); err != nil {
		return err
	}
	settled := result.ReservationID != "" && selectionNoDispatchSettled(ctx, tx, c, attempt, result)
	if !settled && (result.ReservationID != "" || !selectionRetryReason(result.Reason)) {
		return ErrConflict
	}
	return nil
}

func (s *Store) nextSelectionAttempt(ctx context.Context, c *SelectionCommand) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		var raw []byte
		var attempt uint32
		err := tx.QueryRowContext(ctx, `SELECT s.attempt,r.receipt FROM studio_selections s LEFT JOIN studio_selection_reservations r ON r.selection=s.id WHERE s.run_id=? AND s.invocation=? ORDER BY s.attempt DESC LIMIT 1`, c.Run, c.Invocation).Scan(&attempt, &raw)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		c.Attempt = attempt
		if len(raw) == 0 {
			return nil
		}
		var receipt ReservationResult
		if err := json.Unmarshal(raw, &receipt); err != nil {
			return err
		}
		advance := receipt.ReservationID == "" && selectionRetryReason(receipt.Reason)
		advance = advance || receipt.ReservationID != "" && selectionNoDispatchSettled(ctx, tx, *c, attempt, receipt)
		if advance {
			if attempt == ^uint32(0) {
				return ErrConflict
			}
			c.Attempt++
		}
		return nil
	})
}

func (s *Store) failedSelectionAccounts(ctx context.Context, c SelectionCommand) (excluded map[AccountID]bool, reasons []string, blockers []AccountSelectionBlocker, err error) {
	excluded = make(map[AccountID]bool)
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT s.receipt,r.receipt FROM studio_selections s JOIN studio_selection_reservations r ON r.selection=s.id WHERE s.run_id=? AND s.invocation=? AND s.attempt<? ORDER BY s.attempt`, c.Run, c.Invocation, c.Attempt)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var selectedRaw, reservationRaw []byte
			if err := rows.Scan(&selectedRaw, &reservationRaw); err != nil {
				return err
			}
			var selected SelectionReceipt
			var reservation ReservationResult
			if json.Unmarshal(selectedRaw, &selected) != nil || json.Unmarshal(reservationRaw, &reservation) != nil {
				return ErrConflict
			}
			if reservation.ReservationID != "" || !selectionRetryReason(reservation.Reason) || reservation.Binding != selected.Binding {
				continue
			}
			id := AccountID(selected.Binding.Route.Account)
			account, err := accountAt(ctx, tx, id)
			if err != nil {
				return err
			}
			excluded[id] = true
			reasons = append(reasons, reservation.Reason)
			blockers = append(blockers, AccountSelectionBlocker{AccountName: boundedStudioText(account.Spec.Name, 32), AccountRef: publicAccountRef(id), Reason: reservation.Reason})
		}
		return rows.Err()
	})
	return
}

func selectionNoDispatchSettled(ctx context.Context, tx *sql.Tx, c SelectionCommand, attempt uint32, receipt ReservationResult) bool {
	if receipt.Binding.AgentRun != string(c.Run) || receipt.Binding.Invocation != selectionAttemptIdentity(c.Invocation, attempt) || receipt.Binding.Dispatch != selectionAttemptIdentity(c.Dispatch, attempt) {
		return false
	}
	budget, err := loadRunBudget(ctx, tx, c.Run)
	if err != nil {
		return false
	}
	for _, action := range budget.SettlementActions {
		if action.Reservation == receipt && action.Outcome == "not_dispatched" && action.Acknowledged {
			return true
		}
	}
	return false
}
