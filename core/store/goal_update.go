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
// titles, summary, design, specs, task briefs, allowed paths and touches. Missing keys keep
// stored design/brief/allowed values; empty design, null brief or empty allowed
// clears that field. A completed goal is rejected. The count is changed records
// (one Goal and/or its Tasks), not changed fields. Existing
// attempt packets are value snapshots; subsequent attempts read the new values
// through Goals and Task.
func (s *Store) UpdateGoal(ctx context.Context, data []byte, by string) (count int, err error) {
	if err := checkBy(by); err != nil {
		return 0, err
	}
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
	err = tx.QueryRowContext(ctx, "SELECT id,title,spec,summary,design FROM goals WHERE id=?", goal.ID).Scan(&old.ID, &old.Title, &old.Spec, &old.Summary, &old.Design)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, &graph.SpecError{Rule: "goal_unregistered", Path: "$.id", Detail: "goal is not registered"}
	}
	if err != nil {
		return 0, fmt.Errorf("read goal for update: %w", err)
	}
	if err = rejectCompletedGoal(ctx, tx, goal.ID); err != nil {
		return 0, err
	}
	if !goal.SummarySet {
		goal.Summary = old.Summary
	}
	if !goal.DesignSet {
		goal.Design = old.Design
	}
	if err := checkReviewDesign(ctx, tx, old, goal); err != nil {
		return 0, err
	}
	changed, err := goalUpdateTasks(ctx, tx, goal.ID, tasks)
	if err != nil {
		return 0, err
	}
	if err := goalUpdateEdges(ctx, tx, goal.ID, edges); err != nil {
		return 0, err
	}
	count, err = writeGoalUpdate(ctx, tx, old, goal, tasks, changed, by, time.Now())
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit goal update: %w", err)
	}
	return count, nil
}

func writeGoalUpdate(ctx context.Context, tx *sql.Tx, old, goal graph.Goal, tasks, changed []graph.Task, by string, now time.Time) (int, error) {
	count := len(changed)
	card := goalUpdateFields(old, goal)
	if card != nil {
		if _, err := tx.ExecContext(ctx, "UPDATE goals SET title=?,spec=?,summary=?,design=? WHERE id=?", goal.Title, goal.Spec, goal.Summary, goal.Design, goal.ID); err != nil {
			return 0, fmt.Errorf("update goal: %w", err)
		}
		count++
	}
	taskChanges := make(map[string]any, len(changed))
	for _, task := range changed {
		allowed, err := encodeTaskPaths(task.Allowed)
		if err != nil {
			return 0, fmt.Errorf("encode updated allowed: %w", err)
		}
		touches, err := encodeTaskPaths(task.Touches)
		if err != nil {
			return 0, fmt.Errorf("encode updated touches: %w", err)
		}
		if _, err := tx.ExecContext(ctx, "UPDATE tasks SET title=?,spec=?,brief=?,allowed=?,touches=?,updated_at=? WHERE goal_id=? AND id=?", task.Title, task.Spec, task.Brief, string(allowed), string(touches), timestamp(now), goal.ID, task.ID); err != nil {
			return 0, fmt.Errorf("update task %s: %w", task.ID, err)
		}
		taskChanges[task.ID] = map[string]any{"title": task.Title, "spec": task.Spec, "brief": task.Brief, "allowed": task.Allowed, "touches": task.Touches}
	}
	for _, task := range tasks {
		fields := make(map[string]any)
		if card != nil {
			fields["goal"] = card
		}
		if value, ok := taskChanges[task.ID]; ok {
			fields["task"] = value
		}
		if len(fields) == 0 {
			continue
		}
		action := map[string]any{"by": by, "action": "update_goal", "changed": fields}
		if err := appendAction(ctx, tx, graph.TaskRef{GoalID: goal.ID, ID: task.ID}, action, now); err != nil {
			return 0, err
		}
	}
	return count, nil
}

func goalUpdateFields(old, goal graph.Goal) map[string]string {
	if old.Title == goal.Title && old.Spec == goal.Spec && old.Summary == goal.Summary && old.Design == goal.Design {
		return nil
	}
	fields := map[string]string{"title": goal.Title, "spec": goal.Spec}
	if old.Summary != goal.Summary {
		fields["summary"] = goal.Summary
	}
	if old.Design != goal.Design {
		fields["design"] = goal.Design
	}
	return fields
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
	for i, task := range tasks {
		old, err := scanTask(tx.QueryRowContext(ctx, "SELECT "+taskColumns+" FROM tasks WHERE goal_id=? AND id=?", goal, task.ID))
		if errors.Is(err, ErrTaskNotFound) {
			return nil, &graph.SpecError{Rule: "task_id_changed", Path: task.ID, Detail: "task is not registered"}
		}
		if err != nil {
			return nil, err
		}
		if !task.BriefSet {
			task.Brief = old.Brief
		}
		if !task.AllowedSet {
			task.Allowed = old.Allowed
		}
		if err := checkUpdatedPaths(i, task); err != nil {
			return nil, err
		}
		if old.Title == task.Title && old.Spec == task.Spec && old.Brief == task.Brief && samePrefixes(old.Allowed, task.Allowed) && samePrefixes(old.Touches, task.Touches) {
			continue
		}
		if old.Status == graph.Done {
			return nil, &graph.SpecError{Rule: "done_task_changed", Path: task.ID, Detail: "done task changes are not allowed"}
		}
		changed = append(changed, task)
	}
	return changed, nil
}

func checkUpdatedPaths(index int, task graph.Task) error {
	for j, touch := range task.Touches {
		if len(task.Allowed) > 0 && !graph.CoversPath(task.Allowed, touch) {
			return &graph.SpecError{Rule: "touches_outside_allowed", Path: fmt.Sprintf("$.tasks[%d].touches[%d]", index, j), Detail: "touch is outside allowed paths"}
		}
	}
	return nil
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
	rows, err := tx.QueryContext(ctx, "SELECT goal_id,from_goal,from_task,to_task FROM task_edges WHERE goal_id=?", goal)
	if err != nil {
		return fmt.Errorf("read edges for update: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var edge graph.Edge
		if err := rows.Scan(&edge.GoalID, &edge.FromGoal, &edge.From, &edge.To); err != nil {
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
