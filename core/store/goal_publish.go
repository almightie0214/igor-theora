package store

import (
	"context"
	"fmt"
)

// SetGoalIssue records the Goal card's GitHub copy number.
func (s *Store) SetGoalIssue(ctx context.Context, goal string, number int) (err error) {
	if number <= 0 {
		return fmt.Errorf("issue number must be positive")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin Goal issue: %w", err)
	}
	defer rollback(tx, &err)
	if err = rejectLandedGoal(ctx, tx, goal); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE goals SET issue=? WHERE id=?", number, goal); err != nil {
		return fmt.Errorf("record Goal issue: %w", err)
	}
	return tx.Commit()
}

// SetGoalPR records the Goal's draft pull request number.
func (s *Store) SetGoalPR(ctx context.Context, goal string, number int) (err error) {
	if number <= 0 {
		return fmt.Errorf("PR number must be positive")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin Goal PR: %w", err)
	}
	defer rollback(tx, &err)
	if err = rejectLandedGoal(ctx, tx, goal); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE goals SET pr=? WHERE id=?", number, goal); err != nil {
		return fmt.Errorf("record Goal PR: %w", err)
	}
	return tx.Commit()
}
