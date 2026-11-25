package store

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/almightie0214/igor-theora/core/graph"
)

type RunTurnNote struct {
	Entry  string `json:"entry"`
	Streak int    `json:"streak"`
}

type ImplementRunTurn struct {
	ID            int64
	Round         int
	Status        string
	Failure       graph.Failure
	PrepareID     int64
	Turn          *RunTurnNote
	ModelProvider string
	ModelName     string
	StartTree     string
	MergeAborted  bool
	HasRequest    bool
}

const implementRunTurnsSQL = `WITH reopen_bound AS MATERIALIZED (
 SELECT COALESCE(MAX(r.id), 0) AS id
 FROM runs r JOIN events e ON e.run_id=r.id AND e.kind='note'
 WHERE r.goal_id=?1 AND r.task_id=?2
 AND CASE WHEN json_valid(e.payload) THEN json_extract(e.payload,'$.operator_action.action') END = 'reopen'
),
last_prepare AS MATERIALIZED (
 SELECT COALESCE(MAX(p.id), 0) AS id
 FROM runs p, reopen_bound rb
 WHERE p.goal_id=?1 AND p.task_id=?2 AND p.attempt=?3
 AND p.parent_run IS NULL AND p.stage='prepare' AND p.status='succeeded'
 AND p.id > rb.id
)
SELECT r.id, r.round, r.status, COALESCE(r.failure,''), lp.id,
 COALESCE((SELECT json_extract(e.payload,'$.run_turn') FROM events e
  WHERE e.run_id=r.id AND e.kind='note'
  AND CASE WHEN json_valid(e.payload) THEN json_type(e.payload,'$.run_turn')='object' ELSE 0 END
  ORDER BY e.seq DESC LIMIT 1), ''),
 COALESCE((SELECT json_extract(e.payload,'$.model_start') FROM events e
  WHERE e.run_id=r.id AND e.kind='note'
  AND CASE WHEN json_valid(e.payload) THEN json_type(e.payload,'$.model_start')='object' ELSE 0 END
  ORDER BY e.seq DESC LIMIT 1), ''),
 COALESCE((SELECT json_extract(e.payload,'$.run_tree.start_tree') FROM events e
  WHERE e.run_id=r.id AND e.kind='note'
  AND CASE WHEN json_valid(e.payload) THEN json_type(e.payload,'$.run_tree.start_tree')='text' ELSE 0 END
  ORDER BY e.seq DESC LIMIT 1), ''),
 EXISTS(SELECT 1 FROM events e
  WHERE e.run_id=r.id AND e.kind='note'
  AND CASE WHEN json_valid(e.payload) THEN json_type(e.payload,'$.merge_aborted')='true' ELSE 0 END),
 EXISTS(SELECT 1 FROM events e
  WHERE e.run_id=r.id AND e.kind='model_request'
  AND CASE WHEN json_valid(e.payload) THEN COALESCE(json_extract(e.payload,'$.Refresh'),0)=0 AND json_type(e.payload,'$.OutputSchema') IS NULL ELSE 0 END)
FROM runs r, reopen_bound rb, last_prepare lp
WHERE r.goal_id=?1 AND r.task_id=?2 AND r.attempt=?3
 AND r.parent_run IS NULL AND r.stage='implement'
 AND r.id > rb.id
ORDER BY r.id`

// ImplementRunTurns reads all root implement runs of an attempt after the last reopen along with
// their turn/start/tree/abort notes, real-request flag, and the latest succeeded prepare ID.
func (s *Store) ImplementRunTurns(ctx context.Context, ref graph.TaskRef, attempt int) ([]ImplementRunTurn, error) {
	if ref.GoalID == "" || ref.ID == "" || attempt <= 0 {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx, implementRunTurnsSQL, ref.GoalID, ref.ID, attempt)
	if err != nil {
		return nil, fmt.Errorf("query implement run turns: %w", err)
	}
	defer rows.Close()
	var out []ImplementRunTurn
	for rows.Next() {
		item, err := scanImplementRunTurn(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func scanImplementRunTurn(row interface{ Scan(...any) error }) (ImplementRunTurn, error) {
	var item ImplementRunTurn
	var turnJSON, startJSON string
	if err := row.Scan(&item.ID, &item.Round, &item.Status, &item.Failure, &item.PrepareID,
		&turnJSON, &startJSON, &item.StartTree, &item.MergeAborted, &item.HasRequest); err != nil {
		return item, fmt.Errorf("read implement run turn: %w", err)
	}
	if turnJSON != "" {
		var note RunTurnNote
		if err := json.Unmarshal([]byte(turnJSON), &note); err != nil {
			return item, fmt.Errorf("decode run_turn for run %d: %w", item.ID, err)
		}
		item.Turn = &note
	}
	if startJSON != "" {
		var start struct {
			Provider string
			Model    string
		}
		if err := json.Unmarshal([]byte(startJSON), &start); err != nil {
			return item, fmt.Errorf("decode model_start for run %d: %w", item.ID, err)
		}
		item.ModelProvider, item.ModelName = start.Provider, start.Model
	}
	return item, nil
}
