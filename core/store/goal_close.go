package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

var (
	ErrGoalNotFound       = errors.New("goal not found")
	ErrGoalHasRunningTask = errors.New("cannot close goal with a running task")
)

// Reads and writes share a SQLite snapshot, so a concurrent task start cannot be overwritten.
func (s *Store) CloseGoal(ctx context.Context, goal, reason, by string) (count int, err error) {
	if err := checkBy(by); err != nil {
		return 0, err
	}
	if strings.TrimSpace(reason) == "" {
		return 0, &graph.EventError{Rule: "missing_close_reason"}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin goal close: %w", err)
	}
	defer rollback(tx, &err)
	count, err = closeGoal(ctx, tx, goal, reason, by)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit goal close: %w", err)
	}
	return count, nil
}

func closeGoal(ctx context.Context, tx *sql.Tx, goal, reason, by string) (int, error) {
	if strings.TrimSpace(reason) == "" {
		return 0, &graph.EventError{Rule: "missing_close_reason"}
	}
	tasks, err := goalCloseTasks(ctx, tx, goal)
	if err != nil {
		return 0, err
	}
	now := time.Now()
	count := 0
	for _, task := range tasks {
		if task.Status == graph.Done {
			continue
		}
		tr, err := graph.Next(task, graph.Event{Kind: graph.Close, Reason: reason})
		if err != nil {
			return 0, err
		}
		if err := applyTransition(ctx, tx, task, tr, now); err != nil {
			return 0, err
		}
		if err := appendAction(ctx, tx, graph.TaskRef{GoalID: goal, ID: task.ID}, map[string]any{"by": by, "action": "close_goal", "reason": reason}, now); err != nil {
			return 0, err
		}
		count++
	}
	return count, nil
}

func goalCloseTasks(ctx context.Context, tx *sql.Tx, goal string) ([]graph.Task, error) {
	var exists bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM goals WHERE id=?)", goal).Scan(&exists); err != nil {
		return nil, fmt.Errorf("read goal for close: %w", err)
	}
	if !exists {
		return nil, fmt.Errorf("close goal %s: %w", goal, ErrGoalNotFound)
	}
	var taskID string
	var runID int64
	err := tx.QueryRowContext(ctx, `SELECT t.id,r.id FROM tasks t
		JOIN runs r ON r.goal_id=t.goal_id AND r.task_id=t.id
		WHERE t.goal_id=? AND t.status<>'done' AND r.status='running'
		ORDER BY r.id LIMIT 1`, goal).Scan(&taskID, &runID)
	if err == nil {
		return nil, fmt.Errorf("close goal %s: %w (%s, run %d)", goal, ErrGoalHasRunningTask, taskID, runID)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("read running runs for close: %w", err)
	}
	rows, err := tx.QueryContext(ctx, "SELECT "+taskColumns+" FROM tasks WHERE goal_id=? ORDER BY id", goal)
	if err != nil {
		return nil, fmt.Errorf("read tasks for close: %w", err)
	}
	defer rows.Close()
	var tasks []graph.Task
	for rows.Next() {
		task, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		if task.Status == graph.Running {
			return nil, fmt.Errorf("close goal %s: %w (%s)", goal, ErrGoalHasRunningTask, task.ID)
		}
		tasks = append(tasks, task)
	}
	return tasks, rows.Err()
}
