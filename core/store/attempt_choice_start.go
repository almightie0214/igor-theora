package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

// A newly admitted job can replace stale authority, never an already running judgment.
func (s *Store) StartAttemptAdvice(ctx context.Context, ref graph.TaskRef, sourceID, generation int64, at time.Time) (out Event, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer rollback(tx, &err)
	source, err := attemptAdviceSource(ctx, tx, ref, sourceID)
	if err != nil {
		return out, err
	}
	identity, err := attemptAdviceIdentity(ctx, tx, source)
	if err != nil {
		return out, err
	}
	var selected bool
	if err := tx.QueryRowContext(ctx, `SELECT execution_selected=1 AND status='running' FROM tasks WHERE goal_id=? AND id=?`, ref.GoalID, ref.ID).Scan(&selected); err != nil {
		return out, err
	}
	if !selected || generation != identity.CommandGeneration {
		return out, fmt.Errorf("failure admission generation changed")
	}
	var text string
	if err := tx.QueryRowContext(ctx, `SELECT seq,at,payload FROM events WHERE run_id=? AND kind='note' AND json_type(payload,'$.attempt_advice') IS NOT NULL ORDER BY seq DESC LIMIT 1`, sourceID).Scan(&out.Seq, &text, &out.Payload); err != nil {
		return out, err
	}
	var prior attemptAdviceNote
	if err := json.Unmarshal([]byte(out.Payload), &prior); err != nil {
		return out, err
	}
	if err := checkFailureSource(ctx, tx, sourceID, out.Payload); err != nil {
		return out, err
	}
	var human bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM runs r JOIN events e ON e.run_id=r.id
 WHERE r.parent_run=? AND r.stage='advisor' AND r.status='succeeded' AND r.result->>'$.verdict'='human'
 AND e.kind='note' AND e.payload->>'$.advisor_request.id'=? AND e.payload->>'$.advisor_request.kind'='failure')`, sourceID, out.Seq).Scan(&human); err != nil {
		return out, err
	}
	if human || identity.CommandGeneration == prior.Advice.CommandGeneration {
		out.RunID, out.Kind = sourceID, "note"
		out.At, err = time.Parse(time.RFC3339, text)
		return out, err
	}
	if identity.CommandGeneration < prior.Advice.CommandGeneration {
		return out, fmt.Errorf("failure admission generation moved backwards")
	}
	prior.Advice = identity
	out, err = appendAttemptAdvice(ctx, tx, sourceID, prior, at)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

type attemptAdviceNote struct {
	Advice attemptAdvice  `json:"attempt_advice"`
	Answer *attemptAnswer `json:"attempt_answer,omitempty"`
}

func appendAttemptAdvice(ctx context.Context, tx *sql.Tx, sourceID int64, note attemptAdviceNote, at time.Time) (Event, error) {
	data, err := json.Marshal(note)
	if err != nil {
		return Event{}, err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO events(run_id,at,kind,payload) VALUES(?,?,'note',?)`, sourceID, timestamp(at), string(data))
	if err != nil {
		return Event{}, err
	}
	out := Event{RunID: sourceID, Kind: "note", At: at.UTC().Truncate(time.Second), Payload: string(data)}
	out.Seq, err = result.LastInsertId()
	return out, err
}
