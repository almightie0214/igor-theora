package store

import (
	"context"
	"database/sql"
	"fmt"
	"math"

	"github.com/almightie0214/igor-theora/core/graph"
)

func (s *Store) GoalPriorities(ctx context.Context) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id,priority FROM goals WHERE priority>0 AND id NOT IN "+reservedGoals)
	if err != nil {
		return nil, fmt.Errorf("query goal priorities: %w", err)
	}
	defer rows.Close()
	positions := map[string]int{}
	for rows.Next() {
		var id string
		var priority int
		if err := rows.Scan(&id, &priority); err != nil {
			return nil, fmt.Errorf("read goal priority: %w", err)
		}
		positions[id] = priority
	}
	return positions, rows.Err()
}

// SetGoalPriority changes order, never execution selection. It shares the
// execution generation so admission can detect a changed priority snapshot.
func (s *Store) SetGoalPriority(ctx context.Context, goals []string, expected int64) (generation int64, err error) {
	if expected < 0 {
		return 0, fmt.Errorf("negative expected execution generation")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin goal priority: %w", err)
	}
	defer rollback(tx, &err)
	generation, err = lockExecutionRequest(ctx, tx, expected)
	if err != nil {
		return generation, err
	}
	if err = checkPriorityGoals(ctx, tx, goals); err != nil {
		return generation, err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE goals SET priority=0"); err != nil {
		return generation, fmt.Errorf("clear goal priority: %w", err)
	}
	for i, goal := range goals {
		if _, err = tx.ExecContext(ctx, "UPDATE goals SET priority=? WHERE id=?", i+1, goal); err != nil {
			return generation, fmt.Errorf("write goal priority: %w", err)
		}
	}
	if _, err = tx.ExecContext(ctx, "UPDATE run_control SET command_generation=? WHERE id=1", generation+1); err != nil {
		return generation, fmt.Errorf("write priority generation: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return generation, fmt.Errorf("commit goal priority: %w", err)
	}
	return generation + 1, nil
}

func checkPriorityGoals(ctx context.Context, tx *sql.Tx, goals []string) error {
	seen := make(map[string]bool, len(goals))
	for _, goal := range goals {
		if seen[goal] {
			return fmt.Errorf("duplicate priority goal %q", goal)
		}
		seen[goal] = true
		var known, comparison, unfinished bool
		err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM goals WHERE id=? AND id NOT IN `+reservedGoals+`),
			COALESCE((SELECT compare FROM goals WHERE id=?),0) OR EXISTS(SELECT 1 FROM tasks WHERE goal_id=? AND compare<>''),
			EXISTS(SELECT 1 FROM tasks WHERE goal_id=? AND status<>'done'
			AND NOT (status='blocked' AND substr(COALESCE(blocked_reason,''),1,8)='closed: '))`, goal, goal, goal, goal).Scan(&known, &comparison, &unfinished)
		if err != nil {
			return fmt.Errorf("read priority goal: %w", err)
		}
		if !known || ReservedGoal(goal) || comparison {
			return fmt.Errorf("priority goal %q: %w", goal, graph.ErrExecutionTargetUnknown)
		}
		if !unfinished {
			return fmt.Errorf("priority goal %q: %w", goal, ErrExecutionTargetEnded)
		}
	}
	return nil
}

func clearEndedPriority(ctx context.Context, tx *sql.Tx, goal string) error {
	result, err := tx.ExecContext(ctx, `UPDATE goals SET priority=0 WHERE id=? AND priority>0
		AND NOT EXISTS(SELECT 1 FROM tasks WHERE goal_id=? AND status<>'done'
		AND NOT (status='blocked' AND substr(COALESCE(blocked_reason,''),1,8)='closed: '))`, goal, goal)
	if err != nil {
		return fmt.Errorf("clear ended goal priority: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("read cleared priority count: %w", err)
	}
	if count == 0 {
		return nil
	}
	var generation int64
	if err := tx.QueryRowContext(ctx, "SELECT command_generation FROM run_control WHERE id=1").Scan(&generation); err != nil {
		return fmt.Errorf("read ended goal generation: %w", err)
	}
	if generation == math.MaxInt64 {
		return ErrExecutionSequenceFull
	}
	result, err = tx.ExecContext(ctx, "UPDATE run_control SET command_generation=? WHERE id=1", generation+1)
	return affected(result, err, "write ended goal generation")
}
