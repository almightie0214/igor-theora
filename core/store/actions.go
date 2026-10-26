package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

var (
	ErrAnswerEmpty = errors.New("answer must not be empty")
	ErrInvalidBy   = errors.New("by is not allowed for this action")
	ErrStashBy     = errors.New("stash는 사람만 답할 수 있다")
)

func checkBy(by string) error {
	if by != "human" && by != "maestro" && by != "designer" && by != "engine" {
		return ErrInvalidBy
	}
	return nil
}

func (s *Store) Answer(ctx context.Context, ref graph.TaskRef, text, by string) (err error) {
	if strings.TrimSpace(text) == "" {
		return ErrAnswerEmpty
	}
	if by != "human" && by != "maestro" {
		return ErrInvalidBy
	}
	if by != "human" && strings.EqualFold(strings.TrimSpace(text), "stash") {
		return ErrStashBy
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin answer: %w", err)
	}
	defer rollback(tx, &err)
	task, err := scanTask(tx.QueryRowContext(ctx, "SELECT "+taskColumns+" FROM tasks WHERE goal_id=? AND id=?", ref.GoalID, ref.ID))
	if err != nil {
		return err
	}
	tr, err := graph.Next(task, graph.Event{Kind: graph.Answer})
	if err != nil {
		return err
	}
	var runID int64
	err = tx.QueryRowContext(ctx, `SELECT id FROM runs WHERE goal_id=? AND task_id=? AND stage IN ('implement','merge') AND failure=? AND status='failed' ORDER BY id DESC LIMIT 1`, ref.GoalID, ref.ID, graph.NeedsInput).Scan(&runID)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("needs_input task has no matching implement or merge run")
	}
	if err != nil {
		return fmt.Errorf("read answer run: %w", err)
	}
	now := time.Now()
	answer := struct {
		Question, Answer string
		By               string `json:"by"`
	}{strings.TrimPrefix(task.BlockedReason, "needs_input: "), text, by}
	if err := appendNote(ctx, tx, runID, map[string]any{"operator_answer": answer}, now); err != nil {
		return err
	}
	if err := applyTransition(ctx, tx, task, tr, now); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit answer: %w", err)
	}
	return nil
}

func (s *Store) Retry(ctx context.Context, ref graph.TaskRef, by string, reasons ...string) (err error) {
	if err := checkBy(by); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin retry: %w", err)
	}
	defer rollback(tx, &err)
	task, err := scanTask(tx.QueryRowContext(ctx, "SELECT "+taskColumns+" FROM tasks WHERE goal_id=? AND id=?", ref.GoalID, ref.ID))
	if err != nil {
		return err
	}
	if err := retryTask(ctx, tx, task, by, reasons...); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit retry: %w", err)
	}
	return nil
}

func retryTask(ctx context.Context, tx *sql.Tx, task graph.Task, by string, reasons ...string) error {
	ref := graph.TaskRef{GoalID: task.GoalID, ID: task.ID}
	missing, err := dependenciesMissing(ctx, tx, ref.GoalID, ref.ID)
	if err != nil {
		return err
	}
	tr, err := graph.Next(task, graph.Event{Kind: graph.Retry, AllDependenciesDone: !missing})
	if err != nil {
		return err
	}
	now := time.Now()
	if err := applyTransition(ctx, tx, task, tr, now); err != nil {
		return err
	}
	reason := ""
	if len(reasons) > 0 {
		reason = reasons[0]
	}
	return appendAction(ctx, tx, ref, map[string]any{"by": by, "action": "retry", "reason": reason}, now)
}

func appendAction(ctx context.Context, tx *sql.Tx, ref graph.TaskRef, action map[string]any, now time.Time) error {
	var runID int64
	err := tx.QueryRowContext(ctx, "SELECT id FROM runs WHERE goal_id=? AND task_id=? ORDER BY id DESC LIMIT 1", ref.GoalID, ref.ID).Scan(&runID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read operator action run: %w", err)
	}
	return appendNote(ctx, tx, runID, map[string]any{"operator_action": action}, now)
}

func appendNote(ctx context.Context, tx *sql.Tx, runID int64, payload any, now time.Time) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode note: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO events(run_id,at,kind,payload) VALUES(?,?,'note',?)", runID, timestamp(now), string(data)); err != nil {
		return fmt.Errorf("append event: %w", err)
	}
	return nil
}
