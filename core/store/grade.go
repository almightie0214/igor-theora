package store

import (
	"context"

	"github.com/almightie0214/igor-theora/core/graph"
)

func (s *Store) PendingGrades(ctx context.Context) ([]graph.Task, error) {
	return s.tasks(ctx, `status=? AND json_valid(compare) AND json_type(compare,'$.grader')='object'
 AND NOT EXISTS (SELECT 1 FROM runs r WHERE r.goal_id=tasks.goal_id AND r.task_id=tasks.id
 AND r.attempt=tasks.attempt AND r.stage='grade'
 AND (r.status='succeeded' OR (r.status='failed' AND json_valid(r.result) AND json_extract(r.result,'$.unavailable')=1)))
 AND (SELECT COUNT(*) FROM runs r WHERE r.goal_id=tasks.goal_id AND r.task_id=tasks.id
 AND r.attempt=tasks.attempt AND r.stage='grade' AND r.status='failed' AND COALESCE(r.failure,'')<>'interrupted')<2`, graph.Done)
}
