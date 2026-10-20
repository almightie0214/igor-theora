package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

// TaskLogRun contains run header fields and events from one read snapshot.
// Runs without events after the cursor still have a header.
type TaskLogRun struct {
	Run    Run
	Events []Event
}

const taskLogModelSQL = `CASE WHEN r.status='running' THEN (SELECT ` + runModelSQL + ` FROM runs WHERE runs.id=r.id) ELSE r.model END`

const taskLogQuery = `SELECT r.id,r.goal_id,r.task_id,r.attempt,r.round,r.stage,r.status,COALESCE(r.worktree,''),
 COALESCE(r.progress,''),
 CASE WHEN r.stage='gate' AND json_valid(r.result) THEN json_object('affected',json_extract(r.result,'$.affected')) ELSE '' END,
 ` + taskLogModelSQL + `,e.seq,e.at,e.kind,e.payload FROM runs r
 LEFT JOIN events e ON e.run_id=r.id AND e.seq>?
 WHERE r.goal_id=? AND r.task_id=? AND (?=0 OR r.attempt=?) AND (?=0 OR r.id=?)
 ORDER BY r.id,e.seq`

// TaskLog reads selected runs and events in a single SQLite statement. A global
// after cursor is safe only when no earlier event can be omitted by a later
// run's newer observation. Include run discovery in the same snapshot too.
// Zero attempt or runID selects all attempts or runs, respectively.
func (s *Store) TaskLog(ctx context.Context, ref graph.TaskRef, attempt int, runID, after int64) ([]TaskLogRun, error) {
	rows, err := s.db.QueryContext(ctx, taskLogQuery, after, ref.GoalID, ref.ID, attempt, attempt, runID, runID)
	if err != nil {
		return nil, fmt.Errorf("query task log: %w", err)
	}
	defer rows.Close()
	return readTaskLog(rows)
}

// ScreenRuns reads log header fields only. Nil IDs selects all headers so the
// UI can discover runs created or finished without an accompanying event.
func (s *Store) ScreenRuns(ctx context.Context, ids []int64) ([]Run, error) {
	data, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT r.id,r.goal_id,r.task_id,r.attempt,r.round,r.stage,r.status,
 COALESCE(r.worktree,''),COALESCE(r.progress,''),
 CASE WHEN r.stage='gate' AND json_valid(r.result) THEN json_object('affected',json_extract(r.result,'$.affected')) ELSE '' END,
 `+taskLogModelSQL+` FROM runs r WHERE ?='null' OR r.id IN (SELECT value FROM json_each(?)) ORDER BY r.id`, string(data), string(data))
	if err != nil {
		return nil, fmt.Errorf("query screen runs: %w", err)
	}
	defer rows.Close()
	runs := []Run{}
	for rows.Next() {
		var run Run
		if err := rows.Scan(&run.ID, &run.GoalID, &run.TaskID, &run.Attempt, &run.Round, &run.Stage, &run.Status, &run.Worktree, &run.Progress, &run.Result, &run.Model); err != nil {
			return nil, fmt.Errorf("read screen run: %w", err)
		}
		runs = append(runs, run)
	}
	return runs, rows.Err()
}

// LatestTaskLog selects the latest execution by run ID, not the largest attempt
// number: Retry resets the counter and leaves earlier runs intact. Only headers
// and retry notes are inspected to locate the boundary; old model payloads are
// not loaded. Selection and events come from the same SQLite read snapshot.
func (s *Store) LatestTaskLog(ctx context.Context, ref graph.TaskRef) ([]TaskLogRun, error) {
	rows, err := s.db.QueryContext(ctx, latestTaskLogQuery, ref.GoalID, ref.ID)
	if err != nil {
		return nil, fmt.Errorf("query latest task log: %w", err)
	}
	defer rows.Close()
	return readTaskLog(rows)
}

const latestTaskLogQuery = `WITH task_runs AS (
 SELECT id,attempt,stage FROM runs WHERE goal_id=? AND task_id=?
), latest AS (
 SELECT id,attempt FROM task_runs
 ORDER BY CASE WHEN stage IN ('maestro','release','brief','curate','land') THEN 1 ELSE 0 END,id DESC LIMIT 1
), boundary AS (
 SELECT COALESCE(MAX(r.id),0) AS id FROM task_runs r,latest l
 WHERE r.id<l.id AND (
  (r.stage NOT IN ('maestro','release','brief','curate','land') AND r.attempt!=l.attempt)
  OR EXISTS (SELECT 1 FROM events e WHERE e.run_id=r.id AND e.kind='note'
   AND CASE WHEN json_valid(e.payload) THEN json_extract(e.payload,'$.operator_action.action') END='retry')
 )
)
SELECT r.id,r.goal_id,r.task_id,r.attempt,r.round,r.stage,r.status,COALESCE(r.worktree,''),
 COALESCE(r.progress,''),
 CASE WHEN r.stage='gate' AND json_valid(r.result) THEN json_object('affected',json_extract(r.result,'$.affected')) ELSE '' END,
 ` + taskLogModelSQL + `,e.seq,e.at,e.kind,e.payload FROM runs r
 JOIN task_runs t ON t.id=r.id
 JOIN latest l ON r.attempt=l.attempt
 JOIN boundary b ON r.id>b.id
 LEFT JOIN events e ON e.run_id=r.id
 ORDER BY r.id,e.seq`

func readTaskLog(rows *sql.Rows) ([]TaskLogRun, error) {
	result := []TaskLogRun{}
	for rows.Next() {
		run, event, err := scanTaskLogRow(rows)
		if err != nil {
			return nil, err
		}
		if len(result) == 0 || result[len(result)-1].Run.ID != run.ID {
			result = append(result, TaskLogRun{Run: run, Events: []Event{}})
		}
		if event != nil {
			result[len(result)-1].Events = append(result[len(result)-1].Events, *event)
		}
	}
	return result, rows.Err()
}

func scanTaskLogRow(row interface{ Scan(...any) error }) (Run, *Event, error) {
	var run Run
	var seq sql.NullInt64
	var at, kind, payload sql.NullString
	if err := row.Scan(&run.ID, &run.GoalID, &run.TaskID, &run.Attempt, &run.Round, &run.Stage, &run.Status, &run.Worktree, &run.Progress, &run.Result, &run.Model, &seq, &at, &kind, &payload); err != nil {
		return run, nil, fmt.Errorf("read task log: %w", err)
	}
	if !seq.Valid {
		return run, nil, nil
	}
	when, err := time.Parse(time.RFC3339, at.String)
	if err != nil {
		return run, nil, fmt.Errorf("read task event time: %w", err)
	}
	return run, &Event{Seq: seq.Int64, RunID: run.ID, At: when, Kind: kind.String, Payload: payload.String}, nil
}
