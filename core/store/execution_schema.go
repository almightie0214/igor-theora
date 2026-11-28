package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

type ExecutionControl struct {
	AutoStart  bool
	Generation int64
}

// GoalReviewRunID is a live slot-free attempt 0 review, not an attempt.
type TaskExecution struct {
	Selected                                       bool
	Generation, FirstRequestOrder, GoalReviewRunID int64
}

func (s *Store) ExecutionControl(ctx context.Context) (ExecutionControl, error) {
	var c ExecutionControl
	err := s.db.QueryRowContext(ctx, "SELECT auto_start,command_generation FROM run_control WHERE id=1").Scan(&c.AutoStart, &c.Generation)
	if err != nil {
		return c, fmt.Errorf("read execution control: %w", err)
	}
	return c, nil
}

// A manual parent cold start, not child replacement. Clears intent and pauses running comparisons; keeps request order, paused state, attempts and runs.
// Writer authority invalidates stale UI commands.
func (s *Store) ResetExecution(ctx context.Context) (generation int64, err error) {
	control, err := s.ExecutionControl(ctx)
	if err != nil {
		return 0, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin execution reset: %w", err)
	}
	defer rollback(tx, &err)
	generation, err = lockExecutionRequest(ctx, tx, control.Generation)
	if err != nil {
		return generation, err
	}
	if err = pauseColdComparisons(ctx, tx); err != nil {
		return 0, err
	}
	generation++
	if _, err = tx.ExecContext(ctx, `UPDATE tasks SET execution_selected=0,command_generation=?
		WHERE goal_id NOT IN `+reservedGoals, generation); err != nil {
		return 0, fmt.Errorf("reset task execution: %w", err)
	}
	if _, err = tx.ExecContext(ctx, "UPDATE goals SET stopped=1 WHERE compare=1 OR id IN (SELECT goal_id FROM tasks WHERE compare<>'')"); err != nil {
		return 0, fmt.Errorf("reset comparison execution: %w", err)
	}
	if _, err = tx.ExecContext(ctx, "UPDATE run_control SET auto_start=0,command_generation=? WHERE id=1", generation); err != nil {
		return 0, fmt.Errorf("reset execution control: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit execution reset: %w", err)
	}
	return generation, nil
}

// Pauses running arms before the child exists, so they stay unadmitted until a comparison-only start; keep the attempt, runs, events and worktree.
func pauseColdComparisons(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, "SELECT "+taskColumns+" FROM tasks WHERE compare<>'' AND status='running'")
	if err != nil {
		return fmt.Errorf("read cold comparisons: %w", err)
	}
	defer rows.Close()
	var tasks []graph.Task
	for rows.Next() {
		task, err := scanTask(rows)
		if err != nil {
			return err
		}
		tasks = append(tasks, task)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	now := time.Now()
	for _, task := range tasks {
		tr, err := graph.Next(task, graph.Event{Kind: graph.UserStopped})
		if err != nil {
			return err
		}
		if err := applyTransition(ctx, tx, task, tr, now); err != nil {
			return err
		}
	}
	return nil
}

// One statement for the whole admission read, keyed by {goal, task}; GoalReviewRunID stays with TaskExecution.
func (s *Store) TaskSelections(ctx context.Context) (map[[2]string]TaskExecution, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT t.goal_id,t.id,t.execution_selected,t.command_generation,g.first_request_order
  FROM tasks t JOIN goals g ON g.id=t.goal_id`)
	if err != nil {
		return nil, fmt.Errorf("query task selections: %w", err)
	}
	defer rows.Close()
	selections := make(map[[2]string]TaskExecution)
	for rows.Next() {
		var key [2]string
		var state TaskExecution
		if err := rows.Scan(&key[0], &key[1], &state.Selected, &state.Generation, &state.FirstRequestOrder); err != nil {
			return nil, fmt.Errorf("read task selection: %w", err)
		}
		selections[key] = state
	}
	return selections, rows.Err()
}

func (s *Store) TaskExecution(ctx context.Context, ref graph.TaskRef) (TaskExecution, error) {
	var state TaskExecution
	err := s.db.QueryRowContext(ctx, `SELECT t.execution_selected,t.command_generation,g.first_request_order,
 COALESCE((SELECT MAX(r.id) FROM runs r WHERE r.goal_id=t.goal_id AND r.task_id=t.id
 AND t.goal_review=1 AND r.stage='goal_review' AND r.attempt=0 AND r.status='running'),0)
 FROM tasks t JOIN goals g ON g.id=t.goal_id WHERE t.goal_id=? AND t.id=?`, ref.GoalID, ref.ID).Scan(&state.Selected, &state.Generation, &state.FirstRequestOrder, &state.GoalReviewRunID)
	if errors.Is(err, sql.ErrNoRows) {
		return state, ErrTaskNotFound
	}
	if err != nil {
		return state, fmt.Errorf("read task execution: %w", err)
	}
	return state, nil
}

func executionEvents(ctx context.Context, tx *sql.Tx, task graph.Task, tr graph.Transition, dependenciesDone bool) ([]graph.Event, error) {
	if tr.To != graph.Paused && task.Status != graph.Paused {
		return nil, nil
	}
	var background bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM runs WHERE goal_id=? AND task_id=? AND stage='goal_review' AND attempt=0 AND status='running')`, task.GoalID, task.ID).Scan(&background); err != nil {
		return nil, fmt.Errorf("read transition Goal review: %w", err)
	}
	return []graph.Event{{Kind: graph.UserStopped, GoalReviewRunning: background}, {Kind: graph.ExecutionStarted, AllDependenciesDone: dependenciesDone}}, nil
}
