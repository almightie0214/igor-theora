package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/graph"
)

func assignNewTasks(goalID, origGoalID string, nextSeq int, tasks []graph.Task, edges []graph.Edge) ([]graph.Task, []graph.Edge, error) {
	idMap := make(map[string]string, len(tasks))
	assigned := make([]graph.Task, len(tasks))
	for i, task := range tasks {
		if task.GoalID != "" && task.GoalID != origGoalID && task.GoalID != goalID {
			return nil, nil, fmt.Errorf("task %s belongs to a different goal", task.ID)
		}
		oldID := task.ID
		seq := nextSeq + i
		if _, isOrd := graph.ParseOrdinal(oldID); oldID == "" || isOrd {
			task.ID = graph.TaskID(seq)
		}
		task.GoalID, task.Seq = goalID, seq
		assigned[i] = task
		if oldID != "" {
			idMap[oldID] = task.ID
		}
	}
	mappedEdges, err := remapNewTaskEdges(goalID, origGoalID, idMap, edges)
	return assigned, mappedEdges, err
}

func remapNewTaskEdges(goalID, origGoalID string, idMap map[string]string, edges []graph.Edge) ([]graph.Edge, error) {
	mappedEdges := make([]graph.Edge, len(edges))
	for i, edge := range edges {
		if edge.GoalID != "" && edge.GoalID != origGoalID && edge.GoalID != goalID {
			return nil, fmt.Errorf("edge belongs to a different goal")
		}
		local := edge.FromGoal == "" || edge.FromGoal == origGoalID || edge.FromGoal == goalID
		edge.GoalID = goalID
		if local {
			edge.FromGoal = goalID
			if mapped, ok := idMap[edge.From]; ok {
				edge.From = mapped
			}
		}
		if mapped, ok := idMap[edge.To]; ok {
			edge.To = mapped
		}
		mappedEdges[i] = edge
	}
	return mappedEdges, nil
}

func patchAddDefinition(j, storedCount int, entry map[string]json.RawMessage, defs []map[string]any, given map[string]json.RawMessage, paths map[string]string) ([]map[string]any, error) {
	index := len(defs)
	tempID := strconv.Itoa(index + 1)
	path := fmt.Sprintf("$.add[%d]", j)
	base := fmt.Sprintf("$.tasks[%d]", index)
	paths[base], paths["$.tasks."+tempID], paths[tempID], paths[tempID+".deps"] = path, path, path, path+".deps"
	def := map[string]any{}
	for key, value := range entry {
		if key == "brief" {
			given[tempID] = value
		}
		if key != "deps" {
			def[key] = value
		}
	}
	if err := patchDeclaredDeps(entry, def, storedCount, base, path, paths); err != nil {
		return nil, err
	}
	return append(defs, def), nil
}

func patchUpdateDefinition(j, storedCount int, entry map[string]json.RawMessage, deps map[string][]string, indices map[string]int, defs []map[string]any, given map[string]json.RawMessage, paths map[string]string) error {
	var id string
	if err := json.Unmarshal(entry["id"], &id); err != nil {
		return err
	}
	path := fmt.Sprintf("$.update[%d]", j)
	index, exists := indices[id]
	if !exists {
		return &graph.SpecError{Rule: "task_unregistered", Path: path + ".id", Detail: "task is not registered"}
	}
	base := fmt.Sprintf("$.tasks[%d]", index)
	paths[base], paths["$.tasks."+id], paths[id], paths[id+".deps"] = path, path, path, path+".add_deps"
	for key, value := range entry {
		if key == "brief" {
			given[id] = value
		}
		if key != "add_deps" && key != "drop_deps" {
			defs[index][key] = value
		}
	}
	return patchTaskDeps(entry, defs[index], deps[id], storedCount, base, path, paths)
}

func patchTaskDeps(entry map[string]json.RawMessage, def map[string]any, deps []string, storedCount int, base, path string, paths map[string]string) error {
	var added []string
	if raw, ok := entry["add_deps"]; ok {
		if err := json.Unmarshal(raw, &added); err != nil {
			return err
		}
	}
	paths[base+".deps"] = path + ".add_deps"
	for j, dep := range added {
		dep = remapOrdinalDep(dep, storedCount)
		if slices.Contains(deps, dep) {
			continue
		}
		paths[fmt.Sprintf("%s.deps[%d]", base, len(deps))] = fmt.Sprintf("%s.add_deps[%d]", path, j)
		deps = append(deps, dep)
	}
	def["deps"] = append([]string{}, deps...)
	return nil
}

func patchDeclaredDeps(entry map[string]json.RawMessage, def map[string]any, storedCount int, base, path string, paths map[string]string) error {
	var deps []string
	if raw, ok := entry["deps"]; ok {
		if err := json.Unmarshal(raw, &deps); err != nil {
			return err
		}
	}
	paths[base+".deps"] = path + ".deps"
	if len(deps) > 0 {
		remapped := make([]string, len(deps))
		for j, dep := range deps {
			remapped[j] = remapOrdinalDep(dep, storedCount)
			paths[fmt.Sprintf("%s.deps[%d]", base, j)] = fmt.Sprintf("%s.deps[%d]", path, j)
		}
		def["deps"] = remapped
	}
	return nil
}

func remapOrdinalDep(dep string, offset int) string {
	if ord, ok := graph.ParseOrdinal(dep); ok {
		return strconv.Itoa(offset + ord)
	}
	return dep
}

func assignUpdateTasks(ctx context.Context, tx *sql.Tx, goalID string, update *goalTaskUpdate, edges []graph.Edge) ([]graph.Edge, error) {
	if len(update.added) == 0 {
		return edges, nil
	}
	var nextSeq int
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq),0)+1 FROM tasks WHERE seq > 0`).Scan(&nextSeq); err != nil {
		return nil, fmt.Errorf("allocate task seq: %w", err)
	}
	idMap := make(map[string]string, len(update.added))
	for i := range update.added {
		oldID := update.added[i].ID
		seq := nextSeq + i
		update.added[i].Seq = seq
		update.added[i].ID = graph.TaskID(seq)
		idMap[oldID] = update.added[i].ID
	}
	for i := range update.tasks {
		if mapped, ok := idMap[update.tasks[i].ID]; ok {
			update.tasks[i].ID = mapped
		}
	}
	out := make([]graph.Edge, len(edges))
	for i, edge := range edges {
		if edge.SourceGoal() == goalID {
			if mapped, ok := idMap[edge.From]; ok {
				edge.From = mapped
			}
		}
		if mapped, ok := idMap[edge.To]; ok {
			edge.To = mapped
		}
		out[i] = edge
	}
	return out, nil
}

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
	if task.GoalReview || (task.Status != graph.Pending && task.Status != graph.Blocked) {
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
