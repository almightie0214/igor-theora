package store

import (
	"context"
	"database/sql"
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

const taskLogQuery = `SELECT r.id,r.goal_id,r.task_id,r.attempt,r.round,r.stage,r.status,
 e.seq,e.at,e.kind,e.payload FROM runs r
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
	if err := row.Scan(&run.ID, &run.GoalID, &run.TaskID, &run.Attempt, &run.Round, &run.Stage, &run.Status, &seq, &at, &kind, &payload); err != nil {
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
