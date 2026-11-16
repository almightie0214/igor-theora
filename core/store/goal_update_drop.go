package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/graph"
)

// Delete before merging so validation sees the final graph, including replaced prerequisites.
func dropGoalEdges(ctx context.Context, tx *sql.Tx, patch graph.GoalPatch) (map[string][]string, error) {
	before, err := readGoalDeps(ctx, tx, patch.ID)
	if err != nil {
		return nil, err
	}
	stored, err := readGoalUpdateTasks(ctx, tx, patch.ID)
	if err != nil {
		return nil, err
	}
	for j, entry := range patch.Update {
		var id string
		var deps []string
		if err := json.Unmarshal(entry["id"], &id); err != nil {
			return nil, err
		}
		if raw, ok := entry["drop_deps"]; ok {
			if err := json.Unmarshal(raw, &deps); err != nil {
				return nil, err
			}
		}
		if _, exists := stored[id]; !exists {
			return nil, &graph.SpecError{Rule: "task_unregistered", Path: fmt.Sprintf("$.update[%d].id", j), Detail: "task is not registered"}
		}
		for i, dep := range deps {
			path := fmt.Sprintf("$.update[%d].drop_deps[%d]", j, i)
			if err := dropGoalEdge(ctx, tx, patch.ID, stored[id], dep, path); err != nil {
				return nil, err
			}
		}
	}
	return before, nil
}

func dropGoalEdge(ctx context.Context, tx *sql.Tx, goal string, task graph.Task, dep, path string) error {
	if task.ID == "goal-review" || (task.Status != graph.Pending && task.Status != graph.Blocked) {
		return &graph.SpecError{Rule: "deps_changed", Path: path, Detail: "cannot drop dependencies from " + task.ID + " (" + string(task.Status) + ")"}
	}
	fromGoal, from, cross := strings.Cut(dep, "/")
	if !cross {
		fromGoal, from = goal, dep
	}
	result, err := tx.ExecContext(ctx, "DELETE FROM task_edges WHERE goal_id=? AND from_goal=? AND from_task=? AND to_task=?", goal, fromGoal, from, task.ID)
	if err != nil {
		return fmt.Errorf("drop task dependency: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("count dropped dependencies: %w", err)
	}
	if n != 1 {
		return &graph.SpecError{Rule: "deps_changed", Path: path, Detail: "dependency is not registered"}
	}
	return nil
}

func goalDependencyChanges(before, after map[string][]string, added []graph.Task, changes map[string]map[string]any) int {
	count := 0
	for id := range before {
		if _, ok := after[id]; !ok {
			after[id] = []string{}
		}
	}
	for id, deps := range after {
		if samePrefixes(before[id], deps) || slices.ContainsFunc(added, func(task graph.Task) bool { return task.ID == id }) {
			continue
		}
		if changes[id] == nil {
			changes[id] = make(map[string]any)
			count++
		}
		changes[id]["deps"] = append([]string{}, deps...)
	}
	return count
}
