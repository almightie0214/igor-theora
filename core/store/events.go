package store

import (
	"context"
	"fmt"
	"time"
)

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
