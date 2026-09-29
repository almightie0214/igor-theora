package flow

import (
	"context"
	"database/sql"
)

func loadTaskLifecycles(ctx context.Context, tx *sql.Tx, project ProjectKey, goals []GoalTaskProjection) (map[ScopeTaskRef]TaskLifecycle, error) {
	scope, current, err := currentExecutionScope(ctx, tx, project)
	if err != nil {
		return nil, err
	}
	members := make(map[ScopeTaskRef]bool, len(scope.Members))
	if current {
		for _, ref := range scope.Members {
			members[ref] = true
		}
	}
	states, err := taskLifecycleStates(ctx, tx, project)
	if err != nil {
		return nil, err
	}
	running, err := runningTaskGraphs(ctx, tx, project, scope.Epoch)
	if err != nil {
		return nil, err
	}
	out := make(map[ScopeTaskRef]TaskLifecycle)
	for _, goal := range goals {
		for _, task := range goal.Bundle.Tasks {
			ref := ScopeTaskRef{Goal: goal.Bundle.ID, Task: task.ID}
			out[ref] = taskLifecycle(states[task.ID], members[ref] && running[task.Graph.Revision.ID])
		}
	}
	return out, nil
}

func taskLifecycle(state TaskState, running bool) TaskLifecycle {
	if state == TaskSucceeded {
		return TaskCompleted
	}
	if running {
		return TaskRunning
	}
	return TaskRegistered
}

func taskLifecycleStates(ctx context.Context, tx *sql.Tx, project ProjectKey) (map[TaskID]TaskState, error) {
	rows, err := tx.QueryContext(ctx, "SELECT id,state FROM flow_tasks WHERE project=?", project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[TaskID]TaskState)
	for rows.Next() {
		var id TaskID
		var state TaskState
		if err = rows.Scan(&id, &state); err != nil {
			return nil, err
		}
		out[id] = state
	}
	return out, rows.Err()
}

func runningTaskGraphs(ctx context.Context, tx *sql.Tx, project ProjectKey, epoch int64) (map[GraphID]bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT r.graph_id FROM flow_runs r JOIN flow_claims c ON c.project=r.project AND c.run_id=r.id
 WHERE r.project=? AND r.epoch=? AND r.state='running' AND c.state='active'`, project, epoch)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[GraphID]bool)
	for rows.Next() {
		var graph GraphID
		if err = rows.Scan(&graph); err != nil {
			return nil, err
		}
		out[graph] = true
	}
	return out, rows.Err()
}
