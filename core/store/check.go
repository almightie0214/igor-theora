package store

import (
	"context"
	"fmt"
	"time"
)

type CheckRequest struct {
	Seq, RunID int64
	GoalID     string
}

func (s *Store) RequestCheck(ctx context.Context, runID int64, goal string, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO events(run_id,at,kind,payload)
 SELECT ?,?,'note',json_object('landing_check_request',?) WHERE NOT EXISTS (
 SELECT 1 FROM events WHERE kind='note' AND json_valid(payload)
 AND json_extract(payload,'$.landing_check_request')=?)`, runID, timestamp(at), goal, goal)
	if err != nil {
		return fmt.Errorf("request landing check: %w", err)
	}
	return nil
}

func (s *Store) IsCheckFix(ctx context.Context, goal string) (bool, error) {
	var found bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM events
 WHERE kind='note' AND json_valid(payload) AND json_extract(payload,'$.fix_goal')=?)`, goal).Scan(&found)
	if err != nil {
		return false, fmt.Errorf("find landing check fix: %w", err)
	}
	return found, nil
}

func (s *Store) PendingChecks(ctx context.Context) ([]CheckRequest, error) {
	rows, err := s.db.QueryContext(ctx, `WITH requests AS MATERIALIZED (
 SELECT seq,run_id,json_extract(payload,'$.landing_check_request') AS goal
 FROM events WHERE kind='note' AND json_valid(payload)
 AND json_type(payload,'$.landing_check_request')='text'
 ), checks AS MATERIALIZED (
 SELECT json_extract(e.payload,'$.request') AS request,json_extract(e.payload,'$.landing_check') AS goal,
 COUNT(DISTINCT CASE WHEN r.status='succeeded' THEN r.id END) AS succeeded,
 COUNT(DISTINCT CASE WHEN r.status='failed' AND COALESCE(r.failure,'')<>'interrupted' THEN r.id END) AS failed
 FROM runs r JOIN events e ON e.run_id=r.id
 WHERE r.stage='check' AND e.kind='note' AND json_valid(e.payload)
 GROUP BY request,goal
 ) SELECT q.seq,q.run_id,q.goal FROM requests q LEFT JOIN checks c ON c.request=q.seq AND c.goal=q.goal
 WHERE EXISTS(SELECT 1 FROM tasks WHERE goal_id=q.goal)
 AND NOT EXISTS(SELECT 1 FROM tasks WHERE goal_id=q.goal AND status<>'done')
 AND COALESCE(c.succeeded,0)=0 AND COALESCE(c.failed,0)<2 ORDER BY q.seq`)
	if err != nil {
		return nil, fmt.Errorf("query pending landing checks: %w", err)
	}
	defer rows.Close()
	var requests []CheckRequest
	for rows.Next() {
		var request CheckRequest
		if err := rows.Scan(&request.Seq, &request.RunID, &request.GoalID); err != nil {
			return nil, fmt.Errorf("read pending landing check: %w", err)
		}
		requests = append(requests, request)
	}
	return requests, rows.Err()
}
