package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

// ToolOutput finds a call's stored result across all runs of a Task.
// If a provider reused a call ID, the most recent result takes precedence.
func (s *Store) ToolOutput(ctx context.Context, ref graph.TaskRef, callID string) (string, error) {
	if callID == "" {
		return "", fmt.Errorf("call_id must not be empty")
	}
	var output string
	err := s.db.QueryRowContext(ctx, `SELECT json_extract(e.payload,'$.output')
		FROM events e JOIN runs r ON r.id=e.run_id
		WHERE r.goal_id=? AND r.task_id=? AND e.kind='tool_result'
		AND json_extract(e.payload,'$.call_id')=? ORDER BY e.seq DESC LIMIT 1`,
		ref.GoalID, ref.ID, callID).Scan(&output)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("unknown call_id %q", callID)
	}
	if err != nil {
		return "", fmt.Errorf("read tool output: %w", err)
	}
	return output, nil
}

type Event struct {
	Seq, RunID    int64
	At            time.Time
	Kind, Payload string
}

func (s *Store) AppendEvent(ctx context.Context, runID int64, kind, payload string, at time.Time) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO events(run_id,at,kind,payload) VALUES(?,?,?,?)", runID, timestamp(at), kind, payload)
	if err != nil {
		return fmt.Errorf("append event: %w", err)
	}
	return nil
}

func (s *Store) Events(ctx context.Context, runID int64) ([]Event, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT seq,run_id,at,kind,payload FROM events WHERE run_id=? ORDER BY seq", runID)
	if err != nil {
		return nil, fmt.Errorf("query events: %w", err)
	}
	defer rows.Close()
	var events []Event
	for rows.Next() {
		var event Event
		var at string
		if err := rows.Scan(&event.Seq, &event.RunID, &at, &event.Kind, &event.Payload); err != nil {
			return nil, fmt.Errorf("read event: %w", err)
		}
		if event.At, err = time.Parse(time.RFC3339, at); err != nil {
			return nil, fmt.Errorf("read event time: %w", err)
		}
		events = append(events, event)
	}
	return events, rows.Err()
}
