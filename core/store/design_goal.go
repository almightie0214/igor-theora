package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"github.com/almightie0214/igor-theora/core/graph"
)

func DesignGoalUpdatable(goal graph.Goal) bool {
	return !ReservedGoal(goal.ID) && !goal.Compare
}

func writeDesignGoal(ctx context.Context, tx *sql.Tx, chat int64, body []byte) (string, error) {
	goal, tasks, edges, err := graph.ParseGoalSpec(body)
	if err != nil {
		return "", err
	}
	var compare bool
	err = tx.QueryRowContext(ctx, `SELECT compare FROM goals WHERE id=?`, goal.ID).Scan(&compare)
	exists := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	if !exists || !DesignGoalUpdatable(graph.Goal{ID: goal.ID, Compare: compare}) {
		if err := addGoalTx(ctx, tx, goal, tasks, edges, false); err != nil {
			return "", err
		}
		return goal.ID, linkGoalRoom(ctx, tx, chat, goal.ID)
	}
	body, err = designGoalUpdate(ctx, tx, body, goal.ID, tasks)
	if err != nil {
		return "", err
	}
	_, err = updateGoalTx(ctx, tx, body, "designer", false)
	return goal.ID, err
}

// Omitted Tasks and empty dependency lists keep stored values.
func designGoalUpdate(ctx context.Context, tx *sql.Tx, body []byte, goal string, tasks []graph.Task) ([]byte, error) {
	stored, err := readGoalUpdateTasks(ctx, tx, goal)
	if err != nil {
		return nil, err
	}
	deps, err := readGoalDeps(ctx, tx, goal)
	if err != nil {
		return nil, err
	}
	var card map[string]json.RawMessage
	if err := json.Unmarshal(body, &card); err != nil {
		return nil, err
	}
	var defs []map[string]json.RawMessage
	if err := json.Unmarshal(card["tasks"], &defs); err != nil {
		return nil, err
	}
	patch := map[string]any{"id": card["id"]}
	delete(card, "id")
	delete(card, "tasks")
	patch["goal"] = card
	var add, update []map[string]json.RawMessage
	for i, task := range tasks {
		def := defs[i]
		if _, exists := stored[task.ID]; !exists {
			add = append(add, def)
			continue
		}
		if err := designTaskDeps(def, deps[task.ID]); err != nil {
			return nil, err
		}
		update = append(update, def)
	}
	patch["add"], patch["update"] = append([]map[string]json.RawMessage{}, add...), append([]map[string]json.RawMessage{}, update...)
	return json.Marshal(patch)
}

func designTaskDeps(def map[string]json.RawMessage, stored []string) error {
	var requested []string
	if raw, ok := def["deps"]; ok {
		if err := json.Unmarshal(raw, &requested); err != nil {
			return err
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
