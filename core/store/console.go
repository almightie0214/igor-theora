package store

import (
	"context"
	"fmt"

	"github.com/almightie0214/igor-theora/core/graph"
)

// TaskTimes returns work Task timestamps, excluding the reserved briefing and watch Goals.
func (s *Store) TaskTimes(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT goal_id,id,updated_at FROM tasks WHERE goal_id NOT IN ('theora-briefer','theora-babysitter') ORDER BY goal_id,id")
	if err != nil {
		return nil, fmt.Errorf("query task times: %w", err)
	}
	defer rows.Close()
	times := make(map[string]string)
	for rows.Next() {
		var ref graph.TaskRef
		var at string
		if err := rows.Scan(&ref.GoalID, &ref.ID, &at); err != nil {
			return nil, err
		}
		times[ref.GoalID+"/"+ref.ID] = at
	}
	return times, rows.Err()
}

// LatestTaskRuns returns the latest open task-stage run per Task. Maestro and
// release are independent work and must not replace a Task's current stage.
func (s *Store) LatestTaskRuns(ctx context.Context) ([]Run, error) {
	return s.runs(ctx, `id IN (SELECT MAX(id) FROM runs WHERE status='running'
 AND stage NOT IN ('maestro','release','brief','watch') GROUP BY goal_id,task_id)`)
}

func (s *Store) StageUsage(ctx context.Context) ([]UsageRow, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT stage,COUNT(*),SUM(status='failed'),
 SUM(input_tokens),SUM(cached_input_tokens),SUM(output_tokens) FROM runs GROUP BY stage ORDER BY stage`)
	if err != nil {
		return nil, fmt.Errorf("query stage usage: %w", err)
	}
	defer rows.Close()
	result := []UsageRow{}
	for rows.Next() {
		var row UsageRow
		if err := rows.Scan(&row.ID, &row.Runs, &row.Failed, &row.Input, &row.Cached, &row.Output); err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	return result, rows.Err()
}
