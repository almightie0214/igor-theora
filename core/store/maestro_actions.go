package store

import (
	"context"
	"fmt"

	"github.com/almightie0214/igor-theora/core/graph"
)

// CountMaestroRetries counts successful store actions, even if the process died
// after Retry committed but before the Maestro run's result was written.
func (s *Store) CountMaestroRetries(ctx context.Context, ref graph.TaskRef) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM events e JOIN runs r ON r.id=e.run_id
 WHERE r.goal_id=? AND r.task_id=? AND e.kind='note'
 AND CASE WHEN json_valid(e.payload) THEN json_extract(e.payload,'$.operator_action.by') END='maestro'
 AND CASE WHEN json_valid(e.payload) THEN json_extract(e.payload,'$.operator_action.action') END='retry'`, ref.GoalID, ref.ID).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count maestro retries: %w", err)
	}
	return count, nil
}
