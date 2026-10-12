package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/almightie0214/igor-theora/core/graph"
)

// Completion is derived from Tasks; historical landed_commit is not consulted.
func rejectCompletedGoal(ctx context.Context, tx *sql.Tx, goal string) error {
	var id string
	err := tx.QueryRowContext(ctx, "SELECT id FROM goals WHERE id=?", goal).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrGoalNotFound
	}
	if err != nil {
		return fmt.Errorf("read goal: %w", err)
	}
	var open bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM tasks WHERE goal_id=? AND NOT (status='done' OR (status='blocked' AND COALESCE(blocked_reason,'') GLOB 'closed: *')))`, goal).Scan(&open); err != nil {
		return fmt.Errorf("read goal completion: %w", err)
	}
	if open {
		return nil
	}
	return &graph.SpecError{Rule: "goal_completed", Path: "$.id", Detail: "completed goal changes are not allowed"}
}
