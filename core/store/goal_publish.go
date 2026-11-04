package store

import (
	"context"
	"fmt"
)

func (s *Store) SetGoalIssueIfMissing(ctx context.Context, goal string, number int) (written bool, err error) {
	if number <= 0 {
		return false, fmt.Errorf("issue number must be positive")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("begin Goal issue: %w", err)
	}
	defer rollback(tx, &err)
	var exists bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM goals WHERE id=?)", goal).Scan(&exists); err != nil {
		return false, fmt.Errorf("read Goal issue: %w", err)
	}
	if !exists {
		return false, ErrGoalNotFound
	}
	result, err := tx.ExecContext(ctx, "UPDATE goals SET issue=? WHERE id=? AND issue=0", number, goal)
	if err != nil {
		return false, fmt.Errorf("record missing Goal issue: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("count Goal issue update: %w", err)
	}
	return count == 1, tx.Commit()
}
