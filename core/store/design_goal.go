package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/almightie0214/igor-theora/core/graph"
)

func DesignGoalUpdatable(goal graph.Goal) bool {
	return !ReservedGoal(goal.ID) && !goal.Compare
}

func writeDesignGoal(ctx context.Context, tx *sql.Tx, chat int64, body []byte) (string, []byte, error) {
	goal, tasks, edges, err := graph.ParseDraftGoalSpec(body)
	if err != nil {
		return "", nil, err
	}
	if goal.ID == "" {
		created, assigned, err := addGoalTx(ctx, tx, goal, tasks, edges, false)
		if err != nil {
			return "", nil, err
		}
		if err := linkGoalRoom(ctx, tx, chat, created.ID); err != nil {
			return "", nil, err
		}
		idMap := make(map[string]string, len(tasks))
		for i := range tasks {
			idMap[strconv.Itoa(i+1)] = assigned[i].ID
		}
		updated, err := rewriteDraftBodyIDs(body, created.ID, idMap)
		return created.ID, updated, err
	}
	var compare bool
	err = tx.QueryRowContext(ctx, `SELECT compare FROM goals WHERE id=?`, goal.ID).Scan(&compare)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, &graph.SpecError{Rule: "goal_unregistered", Path: "$.id", Detail: "goal is not registered"}
	}
	if err != nil {
		return "", nil, err
	}
	if !DesignGoalUpdatable(graph.Goal{ID: goal.ID, Compare: compare}) {
		return "", nil, &graph.SpecError{Rule: "goal_compare", Path: "$.id", Detail: "compare goal cannot be updated by a draft"}
	}
	patchBody, addOrdinals, err := designGoalUpdate(ctx, tx, body, goal.ID, tasks)
	if err != nil {
		return "", nil, err
	}
	_, added, err := updateGoalTxAdded(ctx, tx, patchBody, "designer", false)
	if err != nil {
		return "", nil, err
	}
	idMap := make(map[string]string, len(addOrdinals))
	idx := 0
	for _, task := range added {
		if task.GoalReview || idx >= len(addOrdinals) {
			continue
		}
		idMap[addOrdinals[idx]] = task.ID
		idx++
	}
	updated, err := rewriteDraftBodyIDs(body, goal.ID, idMap)
	return goal.ID, updated, err
}

// Omitted Tasks and empty dependency lists keep stored values.
func designGoalUpdate(ctx context.Context, tx *sql.Tx, body []byte, goal string, tasks []graph.Task) ([]byte, []string, error) {
	stored, err := readGoalUpdateTasks(ctx, tx, goal)
	if err != nil {
		return nil, nil, err
	}
	deps, err := readGoalDeps(ctx, tx, goal)
	if err != nil {
		return nil, nil, err
	}
	var card map[string]json.RawMessage
	if err := json.Unmarshal(body, &card); err != nil {
		return nil, nil, err
	}
	var defs []map[string]json.RawMessage
	if rawTasks, ok := card["tasks"]; ok {
		if err := json.Unmarshal(rawTasks, &defs); err != nil {
			return nil, nil, err
		}
	}
	ordinalToAdd, addOrdinals, err := designDraftAddOrdinals(tasks, defs, stored)
	if err != nil {
		return nil, nil, err
	}
	patch := map[string]any{"id": card["id"]}
	delete(card, "id")
	delete(card, "tasks")
	patch["goal"] = card
	var add, update []map[string]json.RawMessage
	for i, task := range tasks {
		def := defs[i]
		if _, hasID := def["id"]; !hasID {
			if err := remapDesignAddDeps(def, ordinalToAdd); err != nil {
				return nil, nil, err
			}
			add = append(add, def)
			continue
		}
		if err := designTaskDeps(def, deps[task.ID], ordinalToAdd); err != nil {
			return nil, nil, err
		}
		update = append(update, def)
	}
	patch["add"], patch["update"] = append([]map[string]json.RawMessage{}, add...), append([]map[string]json.RawMessage{}, update...)
	out, err := json.Marshal(patch)
	return out, addOrdinals, err
}

func designDraftAddOrdinals(tasks []graph.Task, defs []map[string]json.RawMessage, stored map[string]graph.Task) (map[string]string, []string, error) {
	ordinalToAdd := make(map[string]string)
	var addOrdinals []string
	for i, task := range tasks {
		if _, hasID := defs[i]["id"]; !hasID {
			ord := strconv.Itoa(i + 1)
			addOrdinals = append(addOrdinals, ord)
			ordinalToAdd[ord] = strconv.Itoa(len(addOrdinals))
			continue
		}
		if _, exists := stored[task.ID]; !exists {
			return nil, nil, &graph.SpecError{Rule: "task_unregistered", Path: fmt.Sprintf("$.tasks[%d].id", i), Detail: "task is not registered"}
		}
	}
	return ordinalToAdd, addOrdinals, nil
}

func remapDesignAddDeps(def map[string]json.RawMessage, ordinalToAdd map[string]string) error {
	raw, ok := def["deps"]
	if !ok {
		return nil
	}
	var requested []string
	if err := json.Unmarshal(raw, &requested); err != nil {
		return err
	}
	for i, dep := range requested {
		if mapped, ok := ordinalToAdd[dep]; ok {
			requested[i] = mapped
		}
	}
	def["deps"], _ = json.Marshal(requested)
	return nil
}

func designTaskDeps(def map[string]json.RawMessage, stored []string, ordinalToAdd map[string]string) error {
	var requested []string
	if raw, ok := def["deps"]; ok {
		if err := json.Unmarshal(raw, &requested); err != nil {
			return err
		}
	}
	for i, dep := range requested {
		if mapped, ok := ordinalToAdd[dep]; ok {
			requested[i] = mapped
		}
	}
	added, dropped := []string{}, []string{}
	for _, dep := range requested {
		if !slices.Contains(stored, dep) {
			added = append(added, dep)
		}
	}
	for _, dep := range stored {
		if len(requested) > 0 && !slices.Contains(requested, dep) {
			dropped = append(dropped, dep)
		}
	}
	delete(def, "deps")
	// String slices always marshal; use the same representation for both patch fields.
	def["add_deps"], _ = json.Marshal(added)
	def["drop_deps"], _ = json.Marshal(dropped)
	return nil
}

func rewriteDraftBodyIDs(body []byte, goalID string, ordinalToID map[string]string) ([]byte, error) {
	var card map[string]json.RawMessage
	if err := json.Unmarshal(body, &card); err != nil {
		return nil, err
	}
	card["id"], _ = json.Marshal(goalID)
	if rawTasks, ok := card["tasks"]; ok && len(ordinalToID) > 0 {
		var defs []map[string]json.RawMessage
		if err := json.Unmarshal(rawTasks, &defs); err != nil {
			return nil, err
		}
		for i, def := range defs {
			if assigned, ok := ordinalToID[strconv.Itoa(i+1)]; ok {
				def["id"], _ = json.Marshal(assigned)
			}
			if err := rewriteDraftTaskDeps(def, ordinalToID); err != nil {
				return nil, err
			}
		}
		card["tasks"], _ = json.Marshal(defs)
	}
	return json.Marshal(card)
}

func rewriteDraftTaskDeps(def map[string]json.RawMessage, ordinalToID map[string]string) error {
	rawDeps, ok := def["deps"]
	if !ok {
		return nil
	}
	var deps []string
	if err := json.Unmarshal(rawDeps, &deps); err != nil {
		return err
	}
	for j, dep := range deps {
		if assigned, ok := ordinalToID[dep]; ok {
			deps[j] = assigned
		}
	}
	def["deps"], _ = json.Marshal(deps)
	return nil
}

func startDesignTasks(ctx context.Context, tx *sql.Tx, goal string, before map[string]graph.Task) (bool, error) {
	var generation int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT command_generation FROM run_control WHERE id=1),0)`).Scan(&generation); err != nil {
		return false, err
	}
	var compare bool
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT compare FROM goals WHERE id=?),0)`, goal).Scan(&compare); err != nil {
		return false, err
	}
	if !DesignGoalUpdatable(graph.Goal{ID: goal, Compare: compare}) {
		return false, nil
	}
	tasks, edges, err := executionSnapshot(ctx, tx)
	if err != nil {
		return false, err
	}
	var targets []string
	for _, task := range tasks {
		if task.GoalID != goal {
			continue
		}
		if _, exists := before[task.ID]; !exists {
			targets = append(targets, goal+"/"+task.ID)
		}
	}
	if len(targets) == 0 {
		return false, nil
	}
	refs, err := graph.ExecutionScope(tasks, edges, "tasks", targets, true)
	if err != nil {
		return false, err
	}
	if _, err := lockExecutionRequest(ctx, tx, generation); err != nil {
		return false, err
	}
	if err := writeExecutionSelection(ctx, tx, ExecutionRequest{Scope: "task", Action: "start"}, refs, generation+1); err != nil {
		return false, err
	}
	return true, nil
}

func readGoalDeps(ctx context.Context, tx *sql.Tx, goal string) (map[string][]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT from_goal,from_task,to_task FROM task_edges WHERE goal_id=? ORDER BY from_goal,from_task,to_task`, goal)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	deps := map[string][]string{}
	for rows.Next() {
		var from, dep, to string
		if err := rows.Scan(&from, &dep, &to); err != nil {
			return nil, err
		}
		if from != goal {
			dep = from + "/" + dep
		}
		deps[to] = append(deps[to], dep)
	}
	return deps, rows.Err()
}
