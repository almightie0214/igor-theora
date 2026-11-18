package store

import (
	"context"
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

// RestartAttempt retires an execution invalidated by prerequisites or a path claim.
// Failure choices and user intent race this write under the same transaction lock.
func (s *Store) RestartAttempt(ctx context.Context, ref graph.TaskRef, attempt int, at time.Time) (err error) {
	if attempt <= 0 || at.IsZero() {
		return fmt.Errorf("restart requires attempt and time")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	task, err := scanTask(tx.QueryRowContext(ctx, "SELECT "+taskColumns+" FROM tasks WHERE goal_id=? AND id=?", ref.GoalID, ref.ID))
	if err != nil {
		return err
	}
	if task.Status != graph.Running || task.Attempt != attempt {
		return nil
	}
	var open, prerequisites, selected bool
	err = tx.QueryRowContext(ctx, scopedRunsSQL("r.status", humanTaskSQL)+`SELECT
 EXISTS(SELECT 1 FROM attributed_runs WHERE status='running'),
 EXISTS(SELECT 1 FROM task_edges WHERE goal_id=?1 AND to_task=?2),
 execution_selected FROM tasks WHERE goal_id=?1 AND id=?2`, ref.GoalID, ref.ID).Scan(&open, &prerequisites, &selected)
	if err != nil {
		return err
	}
	if open || (!prerequisites && !task.ClaimRestart) {
		return fmt.Errorf("restart requires joined runs and prerequisites or a current claim restart")
	}
	kind := graph.AttemptContinued
	if !selected {
		kind = graph.UserStopped
	}
	tr, err := graph.Next(task, graph.Event{Kind: kind})
	if err != nil {
		return err
	}
	if err := writeTaskTransition(ctx, tx, task, tr, at); err != nil {
		return err
	}
	return tx.Commit()
}
