package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func attemptAdviceAdmission(ctx context.Context, tx *sql.Tx, source Run, generation int64) (attemptAdvice, error) {
	identity, err := attemptAdviceIdentity(ctx, tx, source)
	if err != nil {
		return identity, err
	}
	var selected bool
	var status string
	var attempt int
	var current int64
	if err := tx.QueryRowContext(ctx, `SELECT execution_selected,status,attempt,command_generation FROM tasks WHERE goal_id=? AND id=?`, source.GoalID, source.TaskID).Scan(&selected, &status, &attempt, &current); err != nil {
		return identity, err
	}
	if status != "running" || attempt != source.Attempt {
		return identity, fmt.Errorf("failure admission requires its running Task attempt")
	}
	if !selected {
		return identity, ErrTaskInputStopped
	}
	if current != generation {
		return identity, fmt.Errorf("failure admission generation changed")
	}
	return identity, nil
}

// The execution owner verifies the same-attempt continuation before queueing.
func (s *Store) QueueAttemptAdvice(ctx context.Context, ref graph.TaskRef, sourceID int64, at time.Time) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	source, err := attemptAdviceSource(ctx, tx, ref, sourceID)
	if err != nil {
		return err
	}
	task, err := scanTask(tx.QueryRowContext(ctx, "SELECT "+taskColumns+" FROM tasks WHERE goal_id=? AND id=?", ref.GoalID, ref.ID))
	if err != nil {
		return err
	}
	var selected, active bool
	if err := tx.QueryRowContext(ctx, `SELECT t.execution_selected,c.attempt_choices_active FROM tasks t CROSS JOIN run_control c WHERE t.goal_id=? AND t.id=? AND c.id=1`, ref.GoalID, ref.ID).Scan(&selected, &active); err != nil {
		return err
	}
	if _, err := attemptAdviceIdentity(ctx, tx, source); err != nil {
		return err
	}
	if !active || task.Status != graph.Blocked || task.Attempt != source.Attempt || task.BlockedReason != string(source.Failure) {
		return fmt.Errorf("past failure is no longer current")
	}
	if !selected {
		return ErrTaskInputStopped
	}
	missing, err := dependenciesMissing(ctx, tx, ref.GoalID, ref.ID)
	if err != nil {
		return err
	}
	tr, err := graph.Next(task, graph.Event{Kind: graph.AttemptAdviceRequested, AllDependenciesDone: !missing})
	if err != nil {
		return err
	}
	if _, err := recordAttemptAdvice(ctx, tx, ref, sourceID, at); err != nil {
		return err
	}
	if err := writeTaskTransition(ctx, tx, task, tr, at); err != nil {
		return err
	}
	return tx.Commit()
}
