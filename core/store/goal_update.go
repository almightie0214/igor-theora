package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

// UpdateGoal validates the same JSON as goal add, then atomically changes only
// titles and specs. The count is changed records (one Goal and/or its Tasks),
// not changed fields. Existing attempt packets are value snapshots; subsequent
// attempts read the new values through Goals and Task.
func (s *Store) UpdateGoal(ctx context.Context, data []byte) (count int, err error) {
	goal, tasks, edges, err := graph.ParseGoalSpec(data)
	if err != nil {
		return 0, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin goal update: %w", err)
	}
	defer rollback(tx, &err)
	var old graph.Goal
	err = tx.QueryRowContext(ctx, "SELECT id,title,spec FROM goals WHERE id=?", goal.ID).Scan(&old.ID, &old.Title, &old.Spec)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, &graph.SpecError{Rule: "goal_unregistered", Path: "$.id", Detail: "goal is not registered"}
	}
	if err != nil {
		return 0, fmt.Errorf("read goal for update: %w", err)
	}
	changed, err := goalUpdateTasks(ctx, tx, goal.ID, tasks)
	if err != nil {
		return 0, err
	}
	if err := goalUpdateEdges(ctx, tx, goal.ID, edges); err != nil {
		return 0, err
	}
	if old.Title != goal.Title || old.Spec != goal.Spec {
		if _, err := tx.ExecContext(ctx, "UPDATE goals SET title=?,spec=? WHERE id=?", goal.Title, goal.Spec, goal.ID); err != nil {
			return 0, fmt.Errorf("update goal: %w", err)
		}
		count++
	}
	now := timestamp(time.Now())
	for _, task := range changed {
		if _, err := tx.ExecContext(ctx, "UPDATE tasks SET title=?,spec=?,updated_at=? WHERE goal_id=? AND id=?", task.Title, task.Spec, now, goal.ID, task.ID); err != nil {
			return 0, fmt.Errorf("update task %s: %w", task.ID, err)
		}
		count++
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit goal update: %w", err)
	}
	return count, nil
}

func goalUpdateTasks(ctx context.Context, tx *sql.Tx, goal string, tasks []graph.Task) ([]graph.Task, error) {
	var size int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM tasks WHERE goal_id=?", goal).Scan(&size); err != nil {
		return nil, fmt.Errorf("count tasks for update: %w", err)
	}
	if size != len(tasks) {
		return nil, &graph.SpecError{Rule: "task_set_changed", Path: "$.tasks", Detail: "task addition or deletion is not allowed"}
	}
	var changed []graph.Task
	for _, task := range tasks {
		old, err := scanTask(tx.QueryRowContext(ctx, "SELECT "+taskColumns+" FROM tasks WHERE goal_id=? AND id=?", goal, task.ID))
		if errors.Is(err, ErrTaskNotFound) {
			return nil, &graph.SpecError{Rule: "task_id_changed", Path: task.ID, Detail: "task is not registered"}
		}
		if err != nil {
			return nil, err
		}
		if !samePrefixes(old.Touches, task.Touches) {
			return nil, &graph.SpecError{Rule: "touches_changed", Path: task.ID, Detail: "touches changes are not allowed"}
		}
		if old.Title == task.Title && old.Spec == task.Spec {
			continue
		}
		if old.Status == graph.Done {
			return nil, &graph.SpecError{Rule: "done_task_changed", Path: task.ID, Detail: "done task changes are not allowed"}
		}
		changed = append(changed, task)
	}
	return changed, nil
}

func samePrefixes(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

func goalUpdateEdges(ctx context.Context, tx *sql.Tx, goal string, edges []graph.Edge) error {
	wanted := make(map[graph.Edge]bool, len(edges))
	for _, edge := range edges {
		wanted[edge] = true
	}
	rows, err := tx.QueryContext(ctx, "SELECT goal_id,from_task,to_task FROM task_edges WHERE goal_id=?", goal)
	if err != nil {
		return fmt.Errorf("read edges for update: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var edge graph.Edge
		if err := rows.Scan(&edge.GoalID, &edge.From, &edge.To); err != nil {
			return fmt.Errorf("read edge for update: %w", err)
		}
		if !wanted[edge] {
			return &graph.SpecError{Rule: "deps_changed", Path: "$.tasks", Detail: "dependency changes are not allowed"}
		}
		delete(wanted, edge)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read edges for update: %w", err)
	}
	if len(wanted) != 0 {
		return &graph.SpecError{Rule: "deps_changed", Path: "$.tasks", Detail: "dependency changes are not allowed"}
	}
	return nil
}
