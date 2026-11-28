package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

type TaskLogRun struct {
	Run    Run
	Events []Event
}

const taskLogModelSQL = `CASE WHEN r.status='running' THEN (SELECT ` + runModelSQL + ` FROM runs WHERE runs.id=r.id) ELSE r.model END`

const taskLogResultSQL = `CASE
 WHEN NOT json_valid(r.result) THEN ''
 WHEN r.failure='stopped_check' THEN json_object('stopped',json_extract(r.result,'$.stopped'))
 ELSE '' END`

const taskLogQuery = `SELECT r.id,r.goal_id,r.task_id,r.attempt,r.round,r.stage,r.status,COALESCE(r.failure,''),COALESCE(r.worktree,''),
 COALESCE(r.progress,''),` + taskLogResultSQL + `,` + taskLogModelSQL + `,e.seq,e.at,e.kind,e.payload FROM runs r
 LEFT JOIN events e ON e.run_id=r.id AND e.seq>?
 WHERE r.goal_id=? AND r.task_id=? AND (?=0 OR r.attempt=?) AND (?=0 OR r.id=?)
 ORDER BY r.id,e.seq`

const designLogQuery = `SELECT r.id,r.goal_id,r.task_id,r.attempt,r.round,r.stage,r.status,COALESCE(r.failure,''),COALESCE(r.worktree,''),
 COALESCE(r.progress,''),` + taskLogResultSQL + `,` + taskLogModelSQL + `,e.seq,e.at,e.kind,e.payload FROM runs r
 LEFT JOIN events e ON e.run_id=r.id AND e.seq>?
 WHERE r.id=? AND r.stage IN ('design','design_review')
 ORDER BY r.id,e.seq`

// A global after cursor is safe only when no earlier event can be omitted by a later run's newer observation.
func (s *Store) TaskLog(ctx context.Context, ref graph.TaskRef, attempt int, runID, after int64) ([]TaskLogRun, error) {
	rows, err := s.db.QueryContext(ctx, taskLogQuery, after, ref.GoalID, ref.ID, attempt, attempt, runID, runID)
	if err != nil {
		return nil, fmt.Errorf("query task log: %w", err)
	}
	defer rows.Close()
	return readTaskLog(rows)
}

func (s *Store) DesignLog(ctx context.Context, runID, after int64) ([]TaskLogRun, error) {
	rows, err := s.db.QueryContext(ctx, designLogQuery, after, runID)
	if err != nil {
		return nil, fmt.Errorf("query design log: %w", err)
	}
	defer rows.Close()
	return readTaskLog(rows)
}

const screenRunsSQL = `SELECT r.id,r.goal_id,r.task_id,r.attempt,r.round,r.stage,r.status,COALESCE(r.failure,''),
 COALESCE(r.worktree,''),COALESCE(r.progress,''),` + taskLogResultSQL + `,` + taskLogModelSQL + ` FROM runs r
 WHERE r.id IN (SELECT value FROM json_each(?) UNION ALL SELECT id FROM runs WHERE id>?) ORDER BY r.id`

// Finished run headers never change, and IDs increase without deletion. Readers only
// need previous running/event runs and IDs after their maximum; nil, 0 reads all.
func (s *Store) ScreenRuns(ctx context.Context, ids []int64, after int64) ([]Run, error) {
	data, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, screenRunsSQL, string(data), after)
	if err != nil {
		return nil, fmt.Errorf("query screen runs: %w", err)
	}
	defer rows.Close()
	runs := []Run{}
	for rows.Next() {
		var run Run
		if err := rows.Scan(&run.ID, &run.GoalID, &run.TaskID, &run.Attempt, &run.Round, &run.Stage, &run.Status, &run.Failure, &run.Worktree, &run.Progress, &run.Result, &run.Model); err != nil {
			return nil, fmt.Errorf("read screen run: %w", err)
		}
		runs = append(runs, run)
	}
	return runs, rows.Err()
}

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
	if err := row.Scan(&run.ID, &run.GoalID, &run.TaskID, &run.Attempt, &run.Round, &run.Stage, &run.Status, &run.Failure, &run.Worktree, &run.Progress, &run.Result, &run.Model, &seq, &at, &kind, &payload); err != nil {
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
