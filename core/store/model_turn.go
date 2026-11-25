package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

type ModelTurn struct {
	SourceRun     int64  `json:"source_run"`
	Attempt       int    `json:"attempt"`
	Generation    int64  `json:"generation"`
	BasisProvider string `json:"basis_provider"`
	BasisModel    string `json:"basis_model"`
	Step          int    `json:"step,omitempty"`
	Keep          bool   `json:"keep,omitempty"`
}

func (s *Store) ModelTurn(ctx context.Context, ref graph.TaskRef, attempt int) (*ModelTurn, error) {
	var data string
	err := s.db.QueryRowContext(ctx, `SELECT json_extract(e.payload,'$.model_turn')
 FROM events e JOIN runs r ON r.id=e.run_id
 WHERE r.goal_id=?1 AND r.task_id=?2 AND e.kind='note'
 AND CASE WHEN json_valid(e.payload) THEN json_extract(e.payload,'$.model_turn.attempt') END=?3
 AND NOT EXISTS(
  SELECT 1 FROM runs s JOIN attempt_advice a ON a.run_id=s.id
  WHERE s.goal_id=?1 AND s.task_id=?2 AND s.attempt=?3 AND s.parent_run IS NULL
  AND a.applied_verdict='split'
  AND s.id>COALESCE((SELECT MAX(ro.id) FROM runs ro JOIN events re ON re.run_id=ro.id AND re.kind='note'
   WHERE ro.goal_id=?1 AND ro.task_id=?2
   AND CASE WHEN json_valid(re.payload) THEN json_extract(re.payload,'$.operator_action.action') END = 'reopen'),0)
 )
 ORDER BY e.seq DESC LIMIT 1`, ref.GoalID, ref.ID, attempt).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read model turn: %w", err)
	}
	var plan ModelTurn
	if err := json.Unmarshal([]byte(data), &plan); err != nil {
		return nil, fmt.Errorf("decode model turn: %w", err)
	}
	return &plan, nil
}

func RecordModelTurnTx(ctx context.Context, tx *sql.Tx, ref graph.TaskRef, plan ModelTurn, at time.Time) error {
	if err := checkModelTurn(plan); err != nil {
		return err
	}
	data, err := json.Marshal(struct {
		Plan ModelTurn `json:"model_turn"`
	}{plan})
	if err != nil {
		return fmt.Errorf("encode model turn: %w", err)
	}
	var existing string
	err = tx.QueryRowContext(ctx, `SELECT e.payload FROM events e JOIN runs r ON r.id=e.run_id
 WHERE e.run_id=? AND r.goal_id=? AND r.task_id=? AND e.kind='note'
 AND CASE WHEN json_valid(e.payload) THEN json_extract(e.payload,'$.model_turn.attempt') END=?
 ORDER BY e.seq LIMIT 1`, plan.SourceRun, ref.GoalID, ref.ID, plan.Attempt).Scan(&existing)
	if err == nil {
		if existing != string(data) {
			return fmt.Errorf("model turn source already has different content")
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("find model turn: %w", err)
	}
	if err := modelTurnOwner(ctx, tx, ref, plan); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO events(run_id,at,kind,payload) VALUES(?,?,'note',?)`, plan.SourceRun, timestamp(at), string(data)); err != nil {
		return fmt.Errorf("record model turn: %w", err)
	}
	return nil
}

func checkModelTurn(plan ModelTurn) error {
	if plan.SourceRun <= 0 || plan.Attempt <= 1 || plan.Generation < 0 {
		return fmt.Errorf("model turn requires source, next attempt and nonnegative generation")
	}
	return nil
}

func modelTurnOwner(ctx context.Context, tx *sql.Tx, ref graph.TaskRef, plan ModelTurn) error {
	var current bool
	err := tx.QueryRowContext(ctx, `SELECT
 r.parent_run IS NULL AND r.status='failed' AND r.attempt+1=?
 AND t.attempt=r.attempt AND t.status='running' AND t.execution_selected=1 AND t.command_generation=?
 FROM runs r JOIN tasks t ON t.goal_id=r.goal_id AND t.id=r.task_id
 WHERE r.id=? AND r.goal_id=? AND r.task_id=?`, plan.Attempt, plan.Generation, plan.SourceRun, ref.GoalID, ref.ID).Scan(&current)
	if err != nil {
		return fmt.Errorf("read model turn source: %w", err)
	}
	if !current {
		return fmt.Errorf("model turn source or execution is no longer current")
	}
	return nil
}
