package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

func (s *Store) RecordAdvisorQuestion(ctx context.Context, runID int64, callID, question, contextText string, at time.Time) (out Event, err error) {
	if strings.TrimSpace(callID) == "" || strings.TrimSpace(question) == "" {
		return out, fmt.Errorf("advisor question requires call_id and question")
	}
	data, err := json.Marshal(struct {
		Question string `json:"advisor_question"`
		CallID   string `json:"advisor_call_id"`
		Context  string `json:"context"`
	}{question, callID, contextText})
	if err != nil {
		return out, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer rollback(tx, &err)
	var stage string
	var parent int64
	if err = tx.QueryRowContext(ctx, `SELECT stage,COALESCE(parent_run,0) FROM runs WHERE id=?`, runID).Scan(&stage, &parent); err != nil {
		return out, err
	}
	if stage != "implement" || parent != 0 {
		return out, fmt.Errorf("advisor question requires a parent implement run")
	}
	var storedAt string
	err = tx.QueryRowContext(ctx, `SELECT seq,run_id,at,kind,payload FROM events WHERE run_id=? AND kind='note'
 AND CASE WHEN json_valid(payload) THEN payload->>'$.advisor_call_id' END=? ORDER BY seq LIMIT 1`, runID, callID).
		Scan(&out.Seq, &out.RunID, &storedAt, &out.Kind, &out.Payload)
	if err == nil {
		if out.Payload != string(data) {
			return Event{}, fmt.Errorf("advisor question call_id already has different content")
		}
	} else if errors.Is(err, sql.ErrNoRows) {
		storedAt = timestamp(at)
		res, insertErr := tx.ExecContext(ctx, `INSERT INTO events(run_id,at,kind,payload) VALUES(?,?,'note',?)`, runID, storedAt, string(data))
		if insertErr != nil {
			return Event{}, insertErr
		}
		out.Seq, err = res.LastInsertId()
		if err != nil {
			return Event{}, err
		}
		out.RunID, out.Kind, out.Payload = runID, "note", string(data)
	} else {
		return Event{}, err
	}
	out.At, err = time.Parse(time.RFC3339, storedAt)
	if err != nil {
		return Event{}, err
	}
	return out, tx.Commit()
}

func (s *Store) AdvisorOwner(ctx context.Context, id int64) (Run, error) {
	return scanRun(s.db.QueryRowContext(ctx, attributedRunsSQL("r.*")+"SELECT "+runColumns+" FROM attributed_runs WHERE id=? AND stage='implement'", id))
}

func (s *Store) AdvisorSources(ctx context.Context) ([]Event, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT e.seq,e.run_id,e.at,e.kind,e.payload FROM events e
 WHERE e.kind='note' AND EXISTS(SELECT 1 FROM run_control WHERE id=1 AND task_inputs_active=1)
 AND CASE WHEN json_valid(e.payload) THEN
 (json_type(e.payload,'$.decision')='object' AND e.payload->>'$.advisor_enabled'=1) OR json_type(e.payload,'$.advisor_question')='text' ELSE 0 END
 ORDER BY e.seq`)
	if err != nil {
		return nil, fmt.Errorf("query advisor sources: %w", err)
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var event Event
		var at string
		if err := rows.Scan(&event.Seq, &event.RunID, &at, &event.Kind, &event.Payload); err != nil {
			return nil, fmt.Errorf("read advisor source: %w", err)
		}
		event.At, err = time.Parse(time.RFC3339, at)
		if err != nil {
			return nil, fmt.Errorf("read advisor source time: %w", err)
		}
		out = append(out, event)
	}
	return out, rows.Err()
}
