package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sort"

	"github.com/almightie0214/igor-theora/core/graph"
)

func writeDesignGoal(ctx context.Context, tx *sql.Tx, body []byte, linked string) error {
	goal, tasks, edges, err := graph.ParseGoalSpec(body)
	if err != nil {
		return err
	}
	if linked == "" {
		return AddGoalTx(ctx, tx, goal, tasks, edges)
	}
	body, err = designGoalUpdate(ctx, tx, body, linked, tasks)
	if err != nil {
		return err
	}
	_, err = UpdateGoalTx(ctx, tx, body, "designer")
	return err
}

// Missing Tasks are not deletions: retain their stored definitions and incoming
// dependencies, including the final review Task added by registration.
func designGoalUpdate(ctx context.Context, tx *sql.Tx, body []byte, goal string, tasks []graph.Task) ([]byte, error) {
	stored, err := readGoalUpdateTasks(ctx, tx, goal)
	if err != nil {
		return nil, err
	}
	for _, task := range tasks {
		delete(stored, task.ID)
	}
	var card map[string]json.RawMessage
	if err := json.Unmarshal(body, &card); err != nil {
		return nil, err
	}
	var defs []json.RawMessage
	if err := json.Unmarshal(card["tasks"], &defs); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(stored))
	for id := range stored {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		task := stored[id]
		rows, err := tx.QueryContext(ctx, `SELECT from_goal,from_task FROM task_edges WHERE goal_id=? AND to_task=? ORDER BY from_goal,from_task`, goal, id)
		if err != nil {
			return nil, err
		}
		deps := []string{}
		for rows.Next() {
			var from, dep string
			if err := rows.Scan(&from, &dep); err != nil {
				return nil, errors.Join(err, rows.Close())
			}
			if from != goal {
				dep = from + "/" + dep
			}
			deps = append(deps, dep)
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return nil, err
		}
		def := map[string]any{"id": id, "title": task.Title, "spec": task.Spec, "touches": append([]string{}, task.Touches...), "allowed": append([]string{}, task.Allowed...), "deps": deps}
		if task.Brief != "" {
			def["brief"] = json.RawMessage(task.Brief)
		}
		raw, err := json.Marshal(def)
		if err != nil {
			return nil, err
		}
		defs = append(defs, raw)
	}
	card["tasks"], err = json.Marshal(defs)
	if err != nil {
		return nil, err
	}
	return json.Marshal(card)
}
