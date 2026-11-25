package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

const CheckGoal = "theora-check"
const CheckTask = "check"

func (s *Store) StartCheckRun(ctx context.Context, run Run) (int64, error) {
	run.GoalID, run.TaskID, run.Stage = CheckGoal, CheckTask, "check"
	return s.startSideRun(ctx, run, "Landing checks", "Reserved for landing checks")
}

func (s *Store) startSideRun(ctx context.Context, run Run, title, spec string) (id int64, err error) {
	if err := checkSideRunStart(run); err != nil {
		return 0, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin %s run: %w", run.Stage, err)
	}
	defer rollback(tx, &err)
	at := timestamp(run.StartedAt)
	if _, err = tx.ExecContext(ctx, `INSERT INTO goals(id,title,spec,seq,created_at)
 SELECT ?,?,?,COALESCE(MAX(seq),0)+1,? FROM goals WHERE true ON CONFLICT(id) DO NOTHING`, run.GoalID, title, spec, at); err != nil {
		return 0, fmt.Errorf("insert %s goal: %w", run.Stage, err)
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO tasks(goal_id,id,title,spec,status,blocked_reason,seq,created_at,updated_at)
 SELECT ?,?,?,?,'blocked',?,COALESCE(MAX(seq),0)+1,?,? FROM tasks WHERE true
 ON CONFLICT(goal_id,id) DO NOTHING`, run.GoalID, run.TaskID, title, spec, "closed: "+strings.ToLower(spec), at, at); err != nil {
		return 0, fmt.Errorf("insert %s task: %w", run.Stage, err)
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO runs(goal_id,task_id,attempt,round,stage,status,started_at,worktree,base_commit,candidate_commit,merged_commit,parent_run)
 VALUES(?,?,?,?,?,'running',?,NULLIF(?,''),NULLIF(?,''),NULLIF(?,''),NULLIF(?,''),NULLIF(?,0))`, run.GoalID, run.TaskID, run.Attempt, run.Round, run.Stage, at, run.Worktree, run.BaseCommit, run.CandidateCommit, run.MergedCommit, run.ParentRun)
	if err != nil {
		return 0, fmt.Errorf("start %s run: %w", run.Stage, err)
	}
	id, err = result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("read %s run id: %w", run.Stage, err)
	}
	if err = tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit %s run: %w", run.Stage, err)
	}
	return id, nil
}

func checkSideRunStart(run Run) error {
	if run.ID != 0 || run.Failure != "" || !run.FinishedAt.IsZero() || run.Result != "" || run.Progress != "" || run.Model != "" {
		return fmt.Errorf("start %s run requires empty output fields", run.Stage)
	}
	if (run.Status != "" && run.Status != "running") || run.StartedAt.IsZero() {
		return fmt.Errorf("start %s run requires running status and a nonzero start time", run.Stage)
	}
	return checkRunStage(run)
}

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

const pendingChecksSQL = `WITH requests AS MATERIALIZED (
 SELECT seq,run_id,json_extract(payload,'$.landing_check_request') AS goal
 FROM events WHERE kind='note' AND CASE WHEN json_valid(payload)
 THEN json_type(payload,'$.landing_check_request')='text' ELSE 0 END
 AND EXISTS(SELECT 1 FROM tasks WHERE goal_id=json_extract(payload,'$.landing_check_request'))
 AND NOT EXISTS(SELECT 1 FROM tasks WHERE goal_id=json_extract(payload,'$.landing_check_request') AND status<>'done')
 ), checks AS MATERIALIZED (
 SELECT json_extract(e.payload,'$.request') AS request,json_extract(e.payload,'$.landing_check') AS goal,
 COUNT(DISTINCT CASE WHEN r.status='succeeded' THEN r.id END) AS succeeded,
 COUNT(DISTINCT CASE WHEN r.status='failed' AND COALESCE(r.failure,'')<>'interrupted' THEN r.id END) AS failed
 FROM requests q CROSS JOIN events e ON json_extract(e.payload,'$.request')=q.seq
 AND json_extract(e.payload,'$.landing_check')=q.goal
 JOIN runs r ON r.id=e.run_id AND r.stage='check'
 WHERE e.kind='note' AND CASE WHEN json_valid(e.payload) THEN
 json_extract(e.payload,'$.request') IS NOT NULL AND json_extract(e.payload,'$.landing_check') IS NOT NULL ELSE 0 END
 GROUP BY request,goal
 ) SELECT q.seq,q.run_id,q.goal FROM requests q LEFT JOIN checks c ON c.request=q.seq AND c.goal=q.goal
 WHERE COALESCE(c.succeeded,0)=0 AND COALESCE(c.failed,0)<2
 AND NOT EXISTS(SELECT 1 FROM landing_check_cancels x WHERE x.request_seq=q.seq) ORDER BY q.seq`

// Both the engine's start path and the selection transaction read the same rows through one scanner.
type checkQueryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func pendingChecks(ctx context.Context, q checkQueryer) ([]CheckRequest, error) {
	rows, err := q.QueryContext(ctx, pendingChecksSQL)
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

func (s *Store) PendingChecks(ctx context.Context) ([]CheckRequest, error) {
	return pendingChecks(ctx, s.db)
}

func (s *Store) CheckCancelled(ctx context.Context, requestSeq int64) (bool, error) {
	var cancelled bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM landing_check_cancels WHERE request_seq=?)`, requestSeq).Scan(&cancelled); err != nil {
		return false, fmt.Errorf("query landing check cancel: %w", err)
	}
	return cancelled, nil
}

func pendingChecksForGoalTx(ctx context.Context, tx *sql.Tx, goal string) ([]CheckRequest, error) {
	requests, err := pendingChecks(ctx, tx)
	if err != nil {
		return nil, err
	}
	var matched []CheckRequest
	for _, request := range requests {
		if request.GoalID == goal {
			matched = append(matched, request)
		}
	}
	return matched, nil
}
