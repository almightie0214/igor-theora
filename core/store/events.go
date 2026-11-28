package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

// If a provider reused a call ID, the most recent result takes precedence.
func (s *Store) ToolOutput(ctx context.Context, ref graph.TaskRef, callID string) (string, error) {
	if callID == "" {
		return "", fmt.Errorf("call_id must not be empty")
	}
	if parts := regexp.MustCompile(`^gate-([0-9]+)-([0-9]+)$`).FindStringSubmatch(callID); parts != nil {
		return s.gateOutput(ctx, ref, callID, parts[1], parts[2])
	}
	return s.LiteralToolOutput(ctx, ref, callID)
}

// LiteralToolOutput reads an opaque tool ID without interpreting reserved references.
func (s *Store) LiteralToolOutput(ctx context.Context, ref graph.TaskRef, callID string) (string, error) {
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

// The nth tool_result, not the nth gate-shaped payload.
func (s *Store) gateOutput(ctx context.Context, ref graph.TaskRef, id, run, ordinal string) (string, error) {
	runID, runErr := strconv.ParseInt(run, 10, 64)
	n, numberErr := strconv.ParseInt(ordinal, 10, 64)
	if runErr != nil || numberErr != nil || runID <= 0 || n <= 0 {
		return "", fmt.Errorf("unknown call_id %q", id)
	}
	var payload string
	err := s.db.QueryRowContext(ctx, `SELECT e.payload FROM events e JOIN runs r ON r.id=e.run_id
		WHERE r.id=? AND r.goal_id=? AND r.task_id=? AND e.kind='tool_result'
		ORDER BY e.seq LIMIT 1 OFFSET ?`, runID, ref.GoalID, ref.ID, n-1).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("unknown call_id %q", id)
	}
	if err != nil {
		return "", fmt.Errorf("read gate output: %w", err)
	}
	var command struct {
		Argv                             json.RawMessage
		Stdout, Stderr                   []byte
		StdoutTruncated, StderrTruncated bool
	}
	if err := json.Unmarshal([]byte(payload), &command); err != nil {
		return "", fmt.Errorf("decode gate output: %w", err)
	}
	if command.Argv == nil {
		return "", fmt.Errorf("unknown call_id %q", id)
	}
	text := string(command.Stdout) + "\n" + string(command.Stderr)
	if command.StdoutTruncated || command.StderrTruncated {
		text = fmt.Sprintf("[gate capture truncated: stdout=%t stderr=%t]\n", command.StdoutTruncated, command.StderrTruncated) + text
	}
	return text, nil
}

type Event struct {
	Seq, RunID    int64
	At            time.Time
	Kind, Payload string
}

func (s *Store) TaskEvent(ctx context.Context, ref graph.TaskRef, seq int64) (Event, error) {
	return s.scanEvent(s.db.QueryRowContext(ctx, `SELECT e.seq,e.run_id,e.at,e.kind,e.payload
  FROM events e JOIN runs r ON r.id=e.run_id
  WHERE e.seq=? AND r.goal_id=? AND r.task_id=?`, seq, ref.GoalID, ref.ID), "task")
}

func (s *Store) DesignEvent(ctx context.Context, seq int64) (Event, error) {
	return s.scanEvent(s.db.QueryRowContext(ctx, `SELECT e.seq,e.run_id,e.at,e.kind,e.payload
  FROM events e JOIN runs r ON r.id=e.run_id
  WHERE e.seq=? AND r.stage IN ('design','design_review')`, seq), "design")
}

func (s *Store) scanEvent(row *sql.Row, scope string) (Event, error) {
	var event Event
	var at string
	err := row.Scan(&event.Seq, &event.RunID, &at, &event.Kind, &event.Payload)
	if errors.Is(err, sql.ErrNoRows) {
		return event, ErrEventNotFound
	}
	if err != nil {
		return event, fmt.Errorf("read %s event: %w", scope, err)
	}
	event.At, err = time.Parse(time.RFC3339, at)
	if err != nil {
		return event, fmt.Errorf("read %s event time: %w", scope, err)
	}
	return event, nil
}

var ErrEventNotFound = errors.New("event not found for task")

// The event and the usage rows it implies share one transaction.
func (s *Store) AppendEvent(ctx context.Context, runID int64, kind, payload string, at time.Time) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("append event: %w", err)
	}
	defer rollback(tx, &err)
	if _, err = tx.ExecContext(ctx, "INSERT INTO events(run_id,at,kind,payload) VALUES(?,?,?,?)", runID, timestamp(at), kind, payload); err != nil {
		return fmt.Errorf("append event: %w", err)
	}
	if err = appendEventUsage(ctx, tx, runID, kind, payload, at); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit event: %w", err)
	}
	return nil
}

func (s *Store) Events(ctx context.Context, runID int64, kinds ...string) ([]Event, error) {
	query := "SELECT seq,run_id,at,kind,payload FROM events WHERE run_id=?"
	args := []any{runID}
	if len(kinds) > 0 {
		query += " AND kind IN (" + placeholders(len(kinds)) + ")"
		for _, kind := range kinds {
			args = append(args, kind)
		}
	}
	rows, err := s.db.QueryContext(ctx, query+" ORDER BY seq", args...)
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

// Request bodies are replaced by their count; the console summary needs no item text.
func (s *Store) ScreenEvents(ctx context.Context, after int64) ([]Event, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT seq,run_id,at,kind,
 CASE WHEN kind='model_request' AND json_valid(payload) THEN json_patch(json_object(
 'Model',json_extract(payload,'$.Model'),'Effort',json_extract(payload,'$.Effort'),'Refresh',json(CASE WHEN json_extract(payload,'$.Refresh') THEN 'true' ELSE 'false' END),
 'Keep',COALESCE(json_extract(payload,'$.Keep'),0)+COALESCE(json_array_length(payload,'$.Items'),0)+COALESCE(json_array_length(payload,'$.Append'),0)),
 json_object('Inputs',json_extract(payload,'$.Inputs')))
 WHEN kind='model_response' AND json_valid(payload) AND json_type(payload,'$.Items')='array' THEN json_set(payload,'$.Items',json((SELECT json_group_array(json_object(
 'type',json_extract(i.value,'$.type'),'content',json_array(json_object('text',substr((SELECT group_concat(CASE WHEN c.type='object' THEN json_extract(c.value,'$.text') END,'') FROM json_each(i.value,'$.content') c),1,161)))))
 FROM json_each(payload,'$.Items') i WHERE CASE WHEN i.type='object' THEN json_extract(i.value,'$.type') IN ('message','function_call') ELSE 0 END)))
 ELSE payload END FROM events WHERE seq>? ORDER BY seq`, after)
	if err != nil {
		return nil, fmt.Errorf("query screen events: %w", err)
	}
	defer rows.Close()
	events := []Event{}
	for rows.Next() {
		var event Event
		var at string
		if err := rows.Scan(&event.Seq, &event.RunID, &at, &event.Kind, &event.Payload); err != nil {
			return nil, fmt.Errorf("read screen event: %w", err)
		}
		if event.At, err = time.Parse(time.RFC3339, at); err != nil {
			return nil, fmt.Errorf("read screen event time: %w", err)
		}
		events = append(events, event)
	}
	return events, rows.Err()
}

func (s *Store) ScreenLastSeq(ctx context.Context) (int64, error) {
	var seq int64
	err := s.db.QueryRowContext(ctx, "SELECT COALESCE(MAX(seq),0) FROM events").Scan(&seq)
	return seq, err
}
