package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// Only trusted, durable Studio no-send evidence permits a fresh attempt.
func validateSelectionAttempt(ctx context.Context, tx *sql.Tx, c SelectionCommand) error {
	var request, receipt []byte
	var attempt uint32
	err := tx.QueryRowContext(ctx, `SELECT s.request,r.receipt,s.attempt FROM studio_selections s LEFT JOIN studio_call_operations r ON r.selection=s.id WHERE s.invocation=? OR s.dispatch=? ORDER BY s.attempt DESC LIMIT 1`, c.Invocation, c.Dispatch).Scan(&request, &receipt, &attempt)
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
	var result CallOperation
	if err = json.Unmarshal(receipt, &result); err != nil {
		return err
	}
	if result.OperationID == "" || !selectionNoDispatchSettled(ctx, tx, c, attempt, result) {
		return ErrConflict
	}
	return nil
}

func (s *Store) nextSelectionAttempt(ctx context.Context, c *SelectionCommand) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		var raw []byte
		var attempt uint32
		err := tx.QueryRowContext(ctx, `SELECT s.attempt,r.receipt FROM studio_selections s LEFT JOIN studio_call_operations r ON r.selection=s.id WHERE json_extract(s.owner,'$.Studio.AgentRun')=? AND s.invocation=? ORDER BY s.attempt DESC LIMIT 1`, c.Run, c.Invocation).Scan(&attempt, &raw)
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
		var receipt CallOperation
		if err := json.Unmarshal(raw, &receipt); err != nil {
			return err
		}
		advance := receipt.OperationID != "" && selectionNoDispatchSettled(ctx, tx, *c, attempt, receipt)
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
	return map[AccountID]bool{}, nil, nil, nil
}

func selectionNoDispatchSettled(ctx context.Context, tx *sql.Tx, c SelectionCommand, attempt uint32, receipt CallOperation) bool {
	if receipt.Binding.AgentRun != string(c.Run) || receipt.Binding.Invocation != selectionAttemptIdentity(c.Invocation, attempt) || receipt.Binding.Dispatch != selectionAttemptIdentity(c.Dispatch, attempt) {
		return false
	}
	budget, err := loadRunBudget(ctx, tx, c.Run)
	if err != nil {
		return false
	}
	for _, action := range budget.SettlementActions {
		if action.Operation == receipt && action.Outcome == "not_dispatched" {
			return true
		}
	}
	return false
}
