package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

// ApplyAttemptContinue follows publication under the Task decision lock.
func (s *Store) ApplyAttemptContinue(ctx context.Context, ref graph.TaskRef, sourceID int64, plan ModelTurn, at time.Time, fallback bool) (err error) {
	if sourceID <= 0 || at.IsZero() {
		return fmt.Errorf("continue requires source and time")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	source, err := attemptAdviceSource(ctx, tx, ref, sourceID)
	if err != nil {
		return err
	}
	verdict, _, err := attemptChoiceApplied(ctx, tx, source)
	if err != nil {
		return err
	}
	if verdict != "" {
		if verdict != string(graph.ChoiceRetry) {
			return fmt.Errorf("failure source already has another applied choice")
		}
		return nil
	}
	body, err := attemptAdviceBody(ctx, tx, source)
	if err != nil {
		return err
	}
	task, _, err := attemptChoiceExecution(ctx, tx, source, body)
	if err != nil {
		return err
	}
	if err := writeAttemptContinue(ctx, tx, task, sourceID, plan, fallback, at); err != nil {
		return err
	}
	return tx.Commit()
}

func writeAttemptContinue(ctx context.Context, tx *sql.Tx, task graph.Task, sourceID int64, plan ModelTurn, fallback bool, at time.Time) error {
	ref := graph.TaskRef{GoalID: task.GoalID, ID: task.ID}
	tr, err := graph.Next(task, graph.Event{Kind: graph.AttemptContinued})
	if err != nil {
		return err
	}
	if plan.SourceRun != sourceID || plan.Attempt != tr.Attempt {
		return fmt.Errorf("model plan must match its failure source and next attempt")
	}
	if err := RecordModelTurnTx(ctx, tx, ref, plan, at); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE attempt_advice SET applied_verdict=?,applied_at=? WHERE run_id=?`, string(graph.ChoiceRetry), timestamp(at), sourceID); err != nil {
		return err
	}
	if err := writeTaskTransition(ctx, tx, task, tr, at); err != nil {
		return err
	}
	return writeFailureChoice(ctx, tx, sourceID, string(graph.ChoiceRetry), 0, fallback, at)
}

// writeFailureChoice records the inbox notice of one retry or split decision.
func writeFailureChoice(ctx context.Context, tx *sql.Tx, sourceID int64, choice string, tasks int, fallback bool, at time.Time) error {
	failure := ""
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(failure,'') FROM runs WHERE id=?`, sourceID).Scan(&failure); err != nil {
		return err
	}
	data, err := json.Marshal(map[string]any{"failure_choice": map[string]any{
		"choice": choice, "failure": failure, "tasks": tasks, "fallback": fallback}})
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO events(run_id,at,kind,payload) VALUES(?,?,'note',?)`, sourceID, timestamp(at), string(data))
	return err
}

func attemptChoiceExecution(ctx context.Context, tx *sql.Tx, source Run, body string) (graph.Task, int64, error) {
	if err := currentAttemptAdvice(ctx, tx, source, body); err != nil {
		return graph.Task{}, 0, err
	}
	task, err := scanTask(tx.QueryRowContext(ctx, "SELECT "+taskColumns+" FROM tasks WHERE goal_id=? AND id=?", source.GoalID, source.TaskID))
	if err != nil {
		return task, 0, err
	}
	var selected bool
	var generation int64
	if err := tx.QueryRowContext(ctx, `SELECT t.execution_selected,c.command_generation FROM tasks t CROSS JOIN run_control c
 WHERE t.goal_id=? AND t.id=? AND c.id=1`, source.GoalID, source.TaskID).Scan(&selected, &generation); err != nil {
		return task, 0, err
	}
	if !selected || task.Attempt != source.Attempt || task.Status != graph.Running {
		return task, 0, fmt.Errorf("choice requires its selected running failed Task execution")
	}
	return task, generation, nil
}
