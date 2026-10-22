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

// ToolOutput finds a call's stored result across all runs of a Task.
// If a provider reused a call ID, the most recent result takes precedence.
func (s *Store) ToolOutput(ctx context.Context, ref graph.TaskRef, callID string) (string, error) {
	if callID == "" {
		return "", fmt.Errorf("call_id must not be empty")
	}
	if parts := regexp.MustCompile(`^gate-([0-9]+)-([0-9]+)$`).FindStringSubmatch(callID); parts != nil {
		return s.gateOutput(ctx, ref, callID, parts[1], parts[2])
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

// gateOutput reads the nth tool_result, not the nth gate-shaped payload.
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

// TaskEvent reads one event only if its run belongs to the selected Task.
func (s *Store) TaskEvent(ctx context.Context, ref graph.TaskRef, seq int64) (Event, error) {
	var event Event
	var at string
	err := s.db.QueryRowContext(ctx, `SELECT e.seq,e.run_id,e.at,e.kind,e.payload
  FROM events e JOIN runs r ON r.id=e.run_id
  WHERE e.seq=? AND r.goal_id=? AND r.task_id=?`, seq, ref.GoalID, ref.ID).
		Scan(&event.Seq, &event.RunID, &at, &event.Kind, &event.Payload)
	if errors.Is(err, sql.ErrNoRows) {
		return event, ErrEventNotFound
	}
	if err != nil {
		return event, fmt.Errorf("read task event: %w", err)
	}
	event.At, err = time.Parse(time.RFC3339, at)
	if err != nil {
		return event, fmt.Errorf("read task event time: %w", err)
	}
	return event, nil
}

var ErrEventNotFound = errors.New("event not found for task")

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

// ScreenEvents reads a global cursor in sequence order. Request conversation
// bodies are replaced by their count; the console summary needs no item text.
func (s *Store) ScreenEvents(ctx context.Context, after int64) ([]Event, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT seq,run_id,at,kind,
 CASE WHEN kind='model_request' AND json_valid(payload) THEN json_object(
 'Model',json_extract(payload,'$.Model'),'Effort',json_extract(payload,'$.Effort'),'Refresh',json(CASE WHEN json_extract(payload,'$.Refresh') THEN 'true' ELSE 'false' END),
 'Keep',COALESCE(json_extract(payload,'$.Keep'),0)+COALESCE(json_array_length(payload,'$.Items'),0)+COALESCE(json_array_length(payload,'$.Append'),0))
 WHEN kind='model_response' AND json_valid(payload) THEN json_object(
 'Provider',json_extract(payload,'$.Provider'),'Model',json_extract(payload,'$.Model'),'Account',json_extract(payload,'$.Account'),
 'Refresh',json(CASE WHEN json_extract(payload,'$.Refresh') THEN 'true' ELSE 'false' END),'Usage',json_extract(payload,'$.Usage'),'Items',json((SELECT json_group_array(json_object(
 'type',json_extract(i.value,'$.type'),'content',json_array(json_object('text',substr((SELECT group_concat(json_extract(c.value,'$.text'),'') FROM json_each(i.value,'$.content') c),1,161)))))
 FROM json_each(payload,'$.Items') i WHERE json_extract(i.value,'$.type') IN ('message','function_call'))))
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

// ReplaceRequestPayloads is the sole exception to append-only events: it replaces
// all model_request payloads in sequence order in one run-level transaction.
// Sequence numbers, timestamps, kinds, and all other events remain untouched.
func (s *Store) ReplaceRequestPayloads(ctx context.Context, runID int64, payloads []json.RawMessage) (err error) {
	for i, payload := range payloads {
		if !json.Valid(payload) {
			return fmt.Errorf("request %d: invalid replacement JSON", i+1)
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin request replacement: %w", err)
	}
	defer rollback(tx, &err)
	seqs, err := requestSequences(ctx, tx, runID)
	if err != nil {
		return err
	}
	if len(seqs) != len(payloads) || len(seqs) == 0 {
		return fmt.Errorf("run %d: request payload count %d, want %d nonzero", runID, len(payloads), len(seqs))
	}
	for i, seq := range seqs {
		result, failure := tx.ExecContext(ctx, "UPDATE events SET payload=? WHERE seq=? AND run_id=? AND kind='model_request'", string(payloads[i]), seq, runID)
		if err := affected(result, failure, "replace request payload"); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit request replacement: %w", err)
	}
	return nil
}

func requestSequences(ctx context.Context, tx *sql.Tx, runID int64) ([]int64, error) {
	rows, err := tx.QueryContext(ctx, "SELECT seq FROM events WHERE run_id=? AND kind='model_request' ORDER BY seq", runID)
	if err != nil {
		return nil, fmt.Errorf("query request sequences: %w", err)
	}
	defer rows.Close()
	var seqs []int64
	for rows.Next() {
		var seq int64
		if err := rows.Scan(&seq); err != nil {
			return nil, fmt.Errorf("read request sequence: %w", err)
		}
		seqs = append(seqs, seq)
	}
	return seqs, rows.Err()
}
