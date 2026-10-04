package flow

import (
	"context"
	"database/sql"
	"encoding/json"
)

// Native effect reconciliation reads the workflow that authorized that effect.
// This snapshot cannot select current work or grant dispatch authority.
func integrationWorkflowSnapshot(ctx context.Context, tx *sql.Tx, q ExecutionRequest) (DecisionSnapshot, error) {
	s := DecisionSnapshot{Units: make(map[WorkID]WorkSnapshot)}
	var goal GoalID
	var task TaskID
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT goal_id,task_id,specification FROM flow_workflows WHERE project=? AND id=?`, q.Project, q.WorkflowRun).Scan(&goal, &task, &raw)
	if err != nil {
		return s, err
	}
	if goal != q.Goal || task != q.Task {
		return s, ErrStaleRun
	}
	var g WorkflowSpecification
	if err = json.Unmarshal(raw, &g); err != nil {
		return s, err
	}
	s.Bundle = GoalBundle{Project: q.Project, ID: q.Goal, Graph: q.TaskGraph, Tasks: []Task{{ID: q.Task, Workflow: g}}}
	rows, err := tx.QueryContext(ctx, `SELECT id,state,COALESCE(accepted_run_id,''),COALESCE(current_execution,'') FROM flow_work_progress WHERE project=? AND workflow_id=?`, q.Project, q.WorkflowRun)
	if err != nil {
		return s, err
	}
	defer rows.Close()
	for rows.Next() {
		var id WorkID
		var n WorkSnapshot
		if err = rows.Scan(&id, &n.State, &n.AcceptedRun, &n.retryRun); err != nil {
			return s, err
		}
		n.HasHistory = n.retryRun != ""
		if n.State == WorkRunning {
			n.ActiveRun = n.retryRun
		}
		s.Units[id] = n
	}
	if err = rows.Err(); err != nil {
		return s, err
	}
	if err = rows.Close(); err != nil {
		return s, err
	}
	err = loadAcceptedOutputs(ctx, tx, &s)
	return s, err
}

func integrationSettlementParked(ctx context.Context, tx *sql.Tx, q ExecutionRequest) (bool, error) {
	var state WorkState
	var run, executionState string
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT p.state,COALESCE(p.current_execution,''),r.state,COALESCE(r.result,o.result) FROM flow_work_progress p JOIN flow_execution_records r ON r.project=p.project AND r.id=p.current_execution LEFT JOIN flow_execution_observations o ON o.project=r.project AND o.run_id=r.id WHERE p.project=? AND p.workflow_id=? AND p.id=?`, q.Project, q.WorkflowRun, q.WorkUnit).Scan(&state, &run, &executionState, &raw)
	if err != nil {
		return false, err
	}
	if run != q.RunID {
		return false, ErrIntegrationSettlement
	}
	if state == WorkParked {
		return true, nil
	}
	current, err := readCurrentWorkflow(ctx, tx, q.Project, q.Task)
	if err != nil {
		return false, err
	}
	if current.ID == q.WorkflowRun || executionState != "observed" {
		return false, nil
	}
	var result SettleCommand
	if err = json.Unmarshal(raw, &result); err != nil {
		return false, err
	}
	// Terminal owner observation is sufficient for scheduling release, but never
	// business acceptance. The reservation effect scan still checks every writer.
	return result.EffectState == "settled" || result.Class == "parked" && result.Reason == "cancelled", nil
}
