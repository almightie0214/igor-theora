package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/almightie0214/igor-theora/core/graph"
)

// Counts committed store actions even if the process died before the Maestro run's result was written.
func (s *Store) CountMaestroRetries(ctx context.Context, ref graph.TaskRef) (int, error) {
	return countMaestroRetries(ctx, s.db, ref)
}

func countMaestroRetries(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, ref graph.TaskRef) (int, error) {
	var count int
	err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM events e JOIN runs r ON r.id=e.run_id
 WHERE r.goal_id=? AND r.task_id=? AND e.kind='note'
 AND CASE WHEN json_valid(e.payload) THEN json_extract(e.payload,'$.operator_action.by') END='maestro'
 AND CASE WHEN json_valid(e.payload) THEN json_extract(e.payload,'$.operator_action.action') END='retry'`, ref.GoalID, ref.ID).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count maestro retries: %w", err)
	}
	return count, nil
}
