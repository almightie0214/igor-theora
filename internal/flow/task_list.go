package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"unicode/utf8"
)

// TaskListProjection is a replacement snapshot, not scope selection or admission
// authority. Definitions and lifecycle states come from the same owner read.
type TaskListProjection struct {
	Project ProjectKey
	Goals   []GoalTaskProjection
}

type GoalTaskProjection struct {
	DisplayKey string `json:",omitempty"`
	Bundle     GoalBundle
	State      GoalState
	Tasks      map[TaskID]TaskLifecycle
}

type TaskLifecycle string

const (
	TaskRegistered TaskLifecycle = "registered"
	TaskRunning    TaskLifecycle = "running"
	TaskCompleted  TaskLifecycle = "completed"
)

func (r Root) QueryTaskList(ctx context.Context, project ProjectKey) (out TaskListProjection, err error) {
	if blank(project) || !utf8.ValidString(string(project)) {
		return out, invalid(InvalidScope, "query.project", "valid Project required")
	}
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	conn, err := r.store.connection(ctx)
	if err != nil {
		return out, err
	}
	defer func() { err = errors.Join(err, conn.Close()) }()
	tx, err := conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer func() {
		if e := tx.Rollback(); !errors.Is(e, sql.ErrTxDone) {
			err = errors.Join(err, e)
		}
	}()
	out = TaskListProjection{Project: project, Goals: []GoalTaskProjection{}}
	out.Goals, err = loadTaskListGoals(ctx, tx, project)
	if err != nil {
		return TaskListProjection{}, err
	}
	keys, err := goalDisplayKeys(ctx, tx, project)
	if err != nil {
		return TaskListProjection{}, err
	}
	lifecycles, err := loadTaskLifecycles(ctx, tx, project, out.Goals)
	if err != nil {
		return TaskListProjection{}, err
	}
	for i := range out.Goals {
		goal := &out.Goals[i]
		goal.DisplayKey = keys[goal.Bundle.ID]
		goal.Tasks = make(map[TaskID]TaskLifecycle)
		for _, task := range goal.Bundle.Tasks {
			goal.Tasks[task.ID] = lifecycles[ScopeTaskRef{Goal: goal.Bundle.ID, Task: task.ID}]
		}
	}
	return out, nil
}

func loadTaskListGoals(ctx context.Context, tx *sql.Tx, project ProjectKey) ([]GoalTaskProjection, error) {
	rows, err := tx.QueryContext(ctx, `SELECT g.definition,o.state FROM flow_goals o JOIN flow_graphs g
 ON g.project=o.project AND g.id=o.graph_id AND g.goal_id=o.id AND g.kind='task' AND g.revision=o.graph_revision
 WHERE o.project=? ORDER BY o.id`, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	goals := []GoalTaskProjection{}
	for rows.Next() {
		var goal GoalTaskProjection
		var raw []byte
		if err := rows.Scan(&raw, &goal.State); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &goal.Bundle); err != nil {
			return nil, err
		}
		goals = append(goals, goal)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	current, err := readCurrentTaskSpecifications(ctx, tx, project, "")
	if err != nil {
		return nil, err
	}
	for i := range goals {
		for j := range goals[i].Bundle.Tasks {
			task := &goals[i].Bundle.Tasks[j]
			specification, found := current[task.ID]
			if !found {
				return nil, sql.ErrNoRows
			}
			task.Workflow = specification
		}
	}
	return goals, nil
}
