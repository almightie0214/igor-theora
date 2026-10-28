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
	SourceRun       int64           `json:"source_run"`
	Attempt         int             `json:"attempt"`
	DecisionSeq     int64           `json:"decision_seq"`
	SettingsVersion uint64          `json:"settings_version"`
	Generation      int64           `json:"generation"`
	Chain           json.RawMessage `json:"chain"`
	BasisProvider   string          `json:"basis_provider"`
	BasisModel      string          `json:"basis_model"`
	BasisIndex      int             `json:"basis_index"`
	SelectedIndex   int             `json:"selected_index"`
	Reason          string          `json:"reason"`
	Cycle           bool            `json:"cycle"`
}

func (s *Store) ModelTurn(ctx context.Context, ref graph.TaskRef, attempt int) (*ModelTurn, error) {
	var data string
	err := s.db.QueryRowContext(ctx, `SELECT json_extract(e.payload,'$.model_turn')
 FROM events e JOIN runs r ON r.id=e.run_id
 WHERE r.goal_id=? AND r.task_id=? AND e.kind='note'
 AND CASE WHEN json_valid(e.payload) THEN json_extract(e.payload,'$.model_turn.attempt') END=?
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

func (s *Store) RecordModelTurn(ctx context.Context, ref graph.TaskRef, plan ModelTurn, at time.Time) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin model turn: %w", err)
	}
	defer rollback(tx, &err)
	if err := RecordModelTurnTx(ctx, tx, ref, plan, at); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit model turn: %w", err)
	}
	return nil
}

// The caller can bind the snapshot and first cycle to the same transaction as its apply note.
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
	if !plan.Cycle {
		return nil
	}
	cycle, err := json.Marshal(struct {
		Plan ModelTurn `json:"model_cycle"`
	}{plan})
	if err != nil {
		return fmt.Errorf("encode model cycle: %w", err)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO events(run_id,at,kind,payload)
 SELECT ?,?,'note',? WHERE NOT EXISTS (
 SELECT 1 FROM events e JOIN runs r ON r.id=e.run_id
 WHERE r.goal_id=? AND r.task_id=? AND e.kind='note'
 AND CASE WHEN json_valid(e.payload) THEN json_type(e.payload,'$.model_cycle')='object' ELSE 0 END)`,
		plan.SourceRun, timestamp(at), string(cycle), ref.GoalID, ref.ID)
	if err != nil {
		return fmt.Errorf("record first model cycle: %w", err)
	}
	return nil
}

func checkModelTurn(plan ModelTurn) error {
	var chain []json.RawMessage
	if err := json.Unmarshal(plan.Chain, &chain); err != nil || len(chain) == 0 {
		return fmt.Errorf("model turn requires a nonempty chain array")
	}
	if plan.BasisIndex < -1 || plan.BasisIndex >= len(chain) || plan.SelectedIndex < 0 || plan.SelectedIndex >= len(chain) {
		return fmt.Errorf("model turn indices outside chain")
	}
	if plan.SourceRun <= 0 || plan.Attempt <= 1 || plan.Generation < 0 {
		return fmt.Errorf("model turn requires source, next attempt and nonnegative generation")
	}
	return nil
}

func modelTurnOwner(ctx context.Context, tx *sql.Tx, ref graph.TaskRef, plan ModelTurn) error {
	var current, comparison bool
	err := tx.QueryRowContext(ctx, `SELECT
 r.parent_run IS NULL AND r.status='failed' AND r.attempt+1=?
 AND t.attempt=r.attempt AND t.status='running' AND t.execution_selected=1 AND t.command_generation=?,
 t.compare<>'' FROM runs r JOIN tasks t ON t.goal_id=r.goal_id AND t.id=r.task_id
 WHERE r.id=? AND r.goal_id=? AND r.task_id=?`, plan.Attempt, plan.Generation, plan.SourceRun, ref.GoalID, ref.ID).Scan(&current, &comparison)
	if err != nil {
		return fmt.Errorf("read model turn source: %w", err)
	}
	if !current {
		return fmt.Errorf("model turn source or execution is no longer current")
	}
	if comparison && plan.Cycle {
		return fmt.Errorf("comparison model turn cannot cycle")
	}
	return nil
}

func (s *Store) ModelCycles(ctx context.Context) ([]Event, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT seq,run_id,at,kind,payload FROM events
 WHERE kind='note' AND CASE WHEN json_valid(payload) THEN json_type(payload,'$.model_cycle')='object' ELSE 0 END ORDER BY seq`)
	if err != nil {
		return nil, fmt.Errorf("query model cycles: %w", err)
	}
	defer rows.Close()
	var events []Event
	for rows.Next() {
		var event Event
		var at string
		if err := rows.Scan(&event.Seq, &event.RunID, &at, &event.Kind, &event.Payload); err != nil {
			return nil, fmt.Errorf("read model cycle: %w", err)
		}
		if event.At, err = time.Parse(time.RFC3339, at); err != nil {
			return nil, fmt.Errorf("read model cycle time: %w", err)
		}
		events = append(events, event)
	}
	return events, rows.Err()
}
