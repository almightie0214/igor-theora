package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

var (
	ErrGoalUnknown  = errors.New("goal unknown")
	ErrGoalFinished = errors.New("goal already finished")
)

func addGoalStoppedColumn(db *sql.DB) error {
	found, err := columnExists(db, "goals", "stopped")
	if err != nil || found {
		return err
	}
	_, err = db.Exec("ALTER TABLE goals ADD COLUMN stopped INTEGER NOT NULL DEFAULT 0")
	if err != nil && !strings.Contains(err.Error(), "duplicate column name: stopped") {
		return fmt.Errorf("add goals.stopped: %w", err)
	}
	return nil
}

// SetGoalStopped changes admission of new work without touching Task state.
func (s *Store) SetGoalStopped(ctx context.Context, goal string, stopped bool) (changed bool, err error) {
	if strings.HasPrefix(goal, "theora-") && !strings.HasPrefix(goal, "theora-compare-") {
		return false, ErrGoalUnknown
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("begin goal stop: %w", err)
	}
	defer rollback(tx, &err)
	// The first write serializes validation and mutation against Task completion.
	result, err := tx.ExecContext(ctx, `UPDATE goals SET stopped=? WHERE id=? AND stopped<>?
 AND EXISTS (SELECT 1 FROM tasks WHERE goal_id=goals.id AND status<>'done'
 AND NOT (status='blocked' AND substr(COALESCE(blocked_reason,''),1,8)='closed: '))`, stopped, goal, stopped)
	if err != nil {
		return false, fmt.Errorf("write goal stop: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	var exists, unfinished bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM goals WHERE id=?),
 EXISTS(SELECT 1 FROM tasks WHERE goal_id=? AND status<>'done'
 AND NOT (status='blocked' AND substr(COALESCE(blocked_reason,''),1,8)='closed: '))`, goal, goal).Scan(&exists, &unfinished)
	if err != nil {
		return false, fmt.Errorf("check goal stop: %w", err)
	}
	if !exists {
		return false, ErrGoalUnknown
	}
	if !unfinished {
		return false, ErrGoalFinished
	}
	if n != 0 && strings.HasPrefix(goal, "theora-compare-") {
		if err := selectCompareGoal(ctx, tx, goal, stopped); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("commit goal stop: %w", err)
	}
	return n != 0, nil
}
