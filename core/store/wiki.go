package store

import (
	"context"
	"fmt"
	"time"
)

const WikiGoal = "theora-wiki"
const WikiTask = "wiki"

func (s *Store) StartWikiRun(ctx context.Context, run Run) (int64, error) {
	run.GoalID, run.TaskID, run.Stage = WikiGoal, WikiTask, "wiki"
	return s.startSideRun(ctx, run, "Project wiki", "Reserved for wiki runs")
}

func (s *Store) RequestWiki(ctx context.Context, runID int64, goal string, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO events(run_id,at,kind,payload)
 SELECT ?,?,'note',json_object('wiki_request',?) WHERE NOT EXISTS (
 SELECT 1 FROM events WHERE kind='note' AND json_valid(payload)
 AND json_extract(payload,'$.wiki_request')=?)`, runID, timestamp(at), goal, goal)
	if err != nil {
		return fmt.Errorf("request wiki: %w", err)
	}
	return nil
}

// Successful runs are not consumed here: only reachable Git trailers establish publication.
func (s *Store) PendingWiki(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `WITH requests AS MATERIALIZED (
 SELECT MIN(seq) AS seq,json_extract(payload,'$.wiki_request') AS goal
 FROM events WHERE kind='note' AND json_valid(payload)
 AND json_type(payload,'$.wiki_request')='text' GROUP BY goal
 ), failures AS MATERIALIZED (
 SELECT j.value AS goal,COUNT(DISTINCT r.id) AS failed
 FROM runs r JOIN events e ON e.run_id=r.id,
 json_each(CASE WHEN json_valid(e.payload) THEN e.payload ELSE '{}' END,'$.wiki_goals') j
 WHERE r.stage='wiki' AND r.status='failed' AND COALESCE(r.failure,'')<>'interrupted'
 AND e.kind='note' AND json_type(e.payload,'$.wiki_goals')='array' AND j.type='text'
 GROUP BY j.value
 ) SELECT q.goal FROM requests q LEFT JOIN failures f ON f.goal=q.goal
 WHERE EXISTS(SELECT 1 FROM tasks WHERE goal_id=q.goal)
 AND NOT EXISTS(SELECT 1 FROM tasks WHERE goal_id=q.goal AND status<>'done')
 AND COALESCE(f.failed,0)<2 ORDER BY q.seq`)
	if err != nil {
		return nil, fmt.Errorf("query pending wiki: %w", err)
	}
	defer rows.Close()
	var goals []string
	for rows.Next() {
		var goal string
		if err := rows.Scan(&goal); err != nil {
			return nil, fmt.Errorf("read pending wiki: %w", err)
		}
		goals = append(goals, goal)
	}
	return goals, rows.Err()
}
