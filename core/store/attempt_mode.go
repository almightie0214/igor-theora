package store

import (
	"context"
	"database/sql"
	"fmt"
)

func ensureAttemptMode(ctx context.Context, tx *sql.Tx) error {
	var found bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pragma_table_info('run_control') WHERE name='attempt_choices_active')`).Scan(&found); err != nil {
		return err
	}
	if !found {
		if _, err := tx.ExecContext(ctx, `ALTER TABLE run_control ADD COLUMN attempt_choices_active INTEGER NOT NULL DEFAULT 0 CHECK (attempt_choices_active IN (0,1))`); err != nil {
			return fmt.Errorf("install attempt choices: %w", err)
		}
	}
	var invalid bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM run_control WHERE typeof(attempt_choices_active)<>'integer' OR attempt_choices_active NOT IN (0,1))`).Scan(&invalid); err != nil {
		return err
	}
	if invalid {
		return fmt.Errorf("invalid attempt choices activation")
	}
	return nil
}

func (s *Store) ActivateAttemptChoices(ctx context.Context) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin attempt choices activation: %w", err)
	}
	defer rollback(tx, &err)
	var value int
	var kind string
	if err := tx.QueryRowContext(ctx, `SELECT attempt_choices_active,typeof(attempt_choices_active) FROM run_control WHERE id=1`).Scan(&value, &kind); err != nil {
		return fmt.Errorf("read attempt choices activation: %w", err)
	}
	if kind != "integer" || (value != 0 && value != 1) {
		return fmt.Errorf("invalid attempt choices activation")
	}
	if value == 1 {
		return nil
	}
	result, err := tx.ExecContext(ctx, `UPDATE run_control SET attempt_choices_active=1 WHERE id=1`)
	if err := affected(result, err, "activate attempt choices"); err != nil {
		return err
	}
	return tx.Commit()
}

// AttemptChoicesActive never installs or activates the failure policy.
func (s *Store) AttemptChoicesActive(ctx context.Context) (bool, error) {
	var value int
	var kind string
	if err := s.db.QueryRowContext(ctx, `SELECT attempt_choices_active,typeof(attempt_choices_active) FROM run_control WHERE id=1`).Scan(&value, &kind); err != nil {
		return false, fmt.Errorf("read attempt choices activation: %w", err)
	}
	if kind != "integer" || (value != 0 && value != 1) {
		return false, fmt.Errorf("invalid attempt choices activation")
	}
	return value == 1, nil
}
