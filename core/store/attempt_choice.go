package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

// ApplyAttemptContinue follows publication under the Task decision lock.
func (s *Store) ApplyAttemptContinue(ctx context.Context, ref graph.TaskRef, sourceID, decisionSeq int64, plan ModelTurn, at time.Time) (err error) {
	if sourceID <= 0 || decisionSeq <= 0 || at.IsZero() {
		return fmt.Errorf("continue requires source, decision and time")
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
	choice, err := attemptChoiceDecision(ctx, tx, source, decisionSeq, "continue")
	if err != nil {
		return err
	}
	applied, err := attemptChoiceApplied(ctx, tx, source)
	if err != nil {
		return err
	}
	if applied != 0 {
		if applied != decisionSeq {
			return fmt.Errorf("failure source already has another applied decision")
		}
		return nil
	}
	task, _, err := attemptChoiceExecution(ctx, tx, source, choice.Situation)
	if err != nil {
		return err
	}
	if err := writeAttemptContinue(ctx, tx, task, sourceID, decisionSeq, plan, at); err != nil {
		return err
	}
	return tx.Commit()
}

func writeAttemptContinue(ctx context.Context, tx *sql.Tx, task graph.Task, sourceID, decisionSeq int64, plan ModelTurn, at time.Time) error {
	ref := graph.TaskRef{GoalID: task.GoalID, ID: task.ID}
	tr, err := graph.Next(task, graph.Event{Kind: graph.AttemptContinued})
	if err != nil {
		return err
	}
	if plan.SourceRun != sourceID || plan.DecisionSeq != decisionSeq || plan.Attempt != tr.Attempt {
		return fmt.Errorf("model plan must match its failure decision and next attempt")
	}
	if err := RecordModelTurnTx(ctx, tx, ref, plan, at); err != nil {
		return err
	}
	if err := writeTaskTransition(ctx, tx, task, tr, at); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE attempt_advice SET applied_decision=?,applied_verdict='continue',applied_at=? WHERE run_id=?`, decisionSeq, timestamp(at), sourceID); err != nil {
		return err
	}
	return nil
}

// AttemptChoiceCurrent checks dispatch authority without changing execution selection.
func (s *Store) AttemptChoiceCurrent(ctx context.Context, ref graph.TaskRef, sourceID int64) (err error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	source, err := attemptAdviceSource(ctx, tx, ref, sourceID)
	if err != nil {
		return err
	}
	body, err := attemptAdviceBody(ctx, tx, source)
	if err != nil {
		return err
	}
	_, _, err = attemptChoiceExecution(ctx, tx, source, body)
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

func (s *Store) AttemptChoiceApplied(ctx context.Context, ref graph.TaskRef, sourceID int64) (applied bool, err error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return false, err
	}
	defer rollback(tx, &err)
	source, err := attemptAdviceSource(ctx, tx, ref, sourceID)
	if err != nil {
		return false, err
	}
	seq, err := attemptChoiceApplied(ctx, tx, source)
	return seq != 0, err
}

// PendingAttemptChoice reads the current attempt before ordinary stage restoration.
// Invalid source rows are errors, not an absent choice.
func (s *Store) PendingAttemptChoice(ctx context.Context, ref graph.TaskRef) (sourceID int64, err error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return 0, err
	}
	defer rollback(tx, &err)
	rows, err := tx.QueryContext(ctx, humanExecutionSQL(humanTaskSQL)+`SELECT r.id FROM execution_runs r
 JOIN attempt_advice a ON a.run_id=r.id WHERE r.parent_run IS NULL ORDER BY r.id`, ref.GoalID, ref.ID)
	if err != nil {
		return 0, err
	}
	var requests []int64
	for rows.Next() {
		var item int64
		if err := rows.Scan(&item); err != nil {
			rows.Close()
			return 0, err
		}
		requests = append(requests, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	if err := rows.Close(); err != nil {
		return 0, err
	}
	for _, item := range requests {
		source, err := attemptAdviceSource(ctx, tx, ref, item)
		if err != nil {
			return 0, err
		}
		body, err := attemptAdviceBody(ctx, tx, source)
		if err != nil {
			return 0, err
		}
		if err := checkFailureSource(ctx, tx, source.ID, body); err != nil {
			return 0, err
		}
		applied, err := attemptChoiceApplied(ctx, tx, source)
		if err != nil {
			return 0, err
		}
		if applied == 0 {
			if sourceID != 0 && sourceID != source.ID {
				return 0, fmt.Errorf("multiple unresolved failure requests")
			}
			sourceID = source.ID
		}
	}
	return sourceID, nil
}

func attemptChoiceApplied(ctx context.Context, tx *sql.Tx, source Run) (int64, error) {
	var seq int64
	var verdict string
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(applied_decision,0),COALESCE(applied_verdict,'') FROM attempt_advice WHERE run_id=?`, source.ID).Scan(&seq, &verdict)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if seq != 0 {
		_, err = attemptChoiceDecision(ctx, tx, source, seq, verdict)
	}
	return seq, err
}
