package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

// ErrClaimRestart leaves ordinary resets to the claim restart finalizer.
var ErrClaimRestart = errors.New("current claim restart requires RestartAttempt")

// ErrTouchesHeld leaves the proposed start unchanged.
type ErrTouchesHeld struct{ Holders []graph.TaskRef }

func (e *ErrTouchesHeld) Error() string { return fmt.Sprintf("task touches held: %v", e.Holders) }

// ClaimRestartSince identifies whether a source attempt was retired by a claim.
// Its durable marker survives advancing the Task to a later attempt.
func (s *Store) ClaimRestartSince(ctx context.Context, ref graph.TaskRef, attempt int) (bool, error) {
	var restart bool
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(restart_attempt)>=?,0) FROM task_claims WHERE goal_id=? AND task_id=?`, attempt, ref.GoalID, ref.ID).Scan(&restart)
	return restart, err
}

// ClaimPaths reserves Task-scoped exclusion paths, not permission to edit them.
func (s *Store) ClaimPaths(ctx context.Context, runID int64, paths, shared []string, at time.Time) (holders []graph.TaskRef, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer rollback(tx, &err)
	task, err := claimOwner(ctx, tx, runID)
	if err != nil {
		return nil, err
	}
	for _, path := range paths {
		if graph.CoversPath(task.Allowed, path) {
			return nil, &DecisionInputError{Reason: "claim path is already allowed: " + path}
		}
	}
	if len(paths) > 0 {
		holders, err = touchesHolders(ctx, tx, task, paths, shared)
		if err != nil {
			return nil, err
		}
	}
	restart := 0
	if len(holders) > 0 {
		restart = task.Attempt
	}
	for _, path := range paths {
		_, err = tx.ExecContext(ctx, `INSERT INTO task_claims(goal_id,task_id,path,restart_attempt,at) VALUES(?,?,?,?,?)
   ON CONFLICT(goal_id,task_id,path) DO UPDATE SET restart_attempt=MAX(task_claims.restart_attempt,excluded.restart_attempt)`, task.GoalID, task.ID, path, restart, timestamp(at))
		if err != nil {
			return nil, fmt.Errorf("claim task path: %w", err)
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return holders, nil
}

func claimOwner(ctx context.Context, tx *sql.Tx, runID int64) (graph.Task, error) {
	var ref graph.TaskRef
	var stage, status string
	var parent int64
	var attempt int
	err := tx.QueryRowContext(ctx, `SELECT goal_id,task_id,stage,status,COALESCE(parent_run,0),attempt FROM runs WHERE id=?`, runID).
		Scan(&ref.GoalID, &ref.ID, &stage, &status, &parent, &attempt)
	if err != nil {
		return graph.Task{}, decisionReadError(err, "claim run does not exist")
	}
	if stage != "implement" || parent != 0 || status != "running" {
		return graph.Task{}, &DecisionInputError{Reason: "claim requires a running parent implement run"}
	}
	task, err := scanTask(tx.QueryRowContext(ctx, "SELECT "+taskColumns+" FROM tasks WHERE goal_id=? AND id=?", ref.GoalID, ref.ID))
	if err != nil {
		return task, err
	}
	if task.Status != graph.Running || task.Attempt != attempt {
		return task, &DecisionInputError{Reason: "claim requires the running Task's current attempt"}
	}
	return task, nil
}

// Both claims and starts use the same running snapshot under the SQLite writer.
func touchesHolders(ctx context.Context, tx *sql.Tx, task graph.Task, paths, shared []string) ([]graph.TaskRef, error) {
	if task.Compare != "" {
		return nil, nil
	}
	rows, err := tx.QueryContext(ctx, "SELECT "+taskColumns+" FROM tasks WHERE status='running' AND compare='' AND NOT (goal_id=? AND id=?) ORDER BY goal_id,id", task.GoalID, task.ID)
	if err != nil {
		return nil, err
	}
	tasks, err := readTasks(rows)
	closeErr := rows.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, closeErr
	}
	var holders []graph.TaskRef
	for _, other := range tasks {
		touches := graph.ExclusionTouches(other)
		if graph.TouchesBlock(paths, touches, shared) {
			holders = append(holders, graph.TaskRef{GoalID: other.GoalID, ID: other.ID, Touches: touches})
		}
	}
	return holders, nil
}

// StartTransition checks exclusion and the transition in one write transaction.
func (s *Store) StartTransition(ctx context.Context, ref graph.TaskRef, tr graph.Transition, shared []string, now time.Time) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	task, err := scanTask(tx.QueryRowContext(ctx, "SELECT "+taskColumns+" FROM tasks WHERE goal_id=? AND id=?", ref.GoalID, ref.ID))
	if err != nil {
		return err
	}
	if err = checkTransition(ctx, tx, task, tr); err != nil {
		return err
	}
	if tr.To != graph.Running || (task.Status != graph.ReadyStatus && task.Status != graph.Paused) {
		return fmt.Errorf("start transition requires ready or paused to running")
	}
	holders, err := touchesHolders(ctx, tx, task, graph.ExclusionTouches(task), shared)
	if err != nil {
		return err
	}
	if len(holders) > 0 {
		return &ErrTouchesHeld{Holders: holders}
	}
	if err = writeTaskTransition(ctx, tx, task, tr, now); err != nil {
		return err
	}
	return tx.Commit()
}
