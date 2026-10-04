package flow

import (
	"context"
	"database/sql"
	"encoding/json"
)

// Exact deterministic owner evidence can make an unaccepted investigation
// obsolete. Its execution/result history and live physical ownership survive;
// only the source-bound work authority ends and its dispatch is cancelled.
func retireResolvedOperationInvestigations(ctx context.Context, tx *sql.Tx, source ExecutionOperationSource) ([]ExecutionDispatch, error) {
	q := source.Request
	g, err := readWorkflowSpecification(ctx, tx, q.Project, q.WorkflowRun)
	if err != nil {
		return nil, err
	}
	var dispatches []ExecutionDispatch
	for _, node := range g.Units {
		if node.Investigation == nil || node.Investigation.Source.Run != q.RunID {
			continue
		}
		origin := node.Investigation.Source
		if origin.Project != q.Project || origin.Goal != q.Goal || origin.Task != q.Task || origin.WorkUnit != q.WorkUnit || origin.ResultDigest != source.ResultDigest {
			return nil, ErrInvestigation
		}
		dispatch, err := retireResolvedInvestigationWork(ctx, tx, q, node.ID)
		if err != nil {
			return nil, err
		}
		if dispatch.RunID != "" {
			dispatches = append(dispatches, dispatch)
		}
	}
	if err := persistStoppedDispatches(ctx, tx, dispatches); err != nil {
		return nil, err
	}
	return dispatches, nil
}

func retireResolvedInvestigationWork(ctx context.Context, tx *sql.Tx, source ExecutionRequest, id WorkID) (ExecutionDispatch, error) {
	var state WorkState
	var run, accepted sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT state,current_execution,accepted_run_id FROM flow_work_progress WHERE project=? AND workflow_id=? AND id=?`, source.Project, source.WorkflowRun, id).Scan(&state, &run, &accepted)
	if err != nil {
		return ExecutionDispatch{}, err
	}
	if accepted.Valid && accepted.String != "" || state == WorkSucceeded || state == WorkSkipped {
		return ExecutionDispatch{}, nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE flow_work_progress SET state='skipped',reason=? WHERE project=? AND workflow_id=? AND id=?`, canonicalJSON([]DecisionReason{{Code: "source_operation_resolved"}}), source.Project, source.WorkflowRun, id); err != nil {
		return ExecutionDispatch{}, err
	}
	if !run.Valid || run.String == "" {
		return ExecutionDispatch{}, nil
	}
	return resolvedInvestigationDispatch(ctx, tx, source, id, run.String)
}

func resolvedInvestigationDispatch(ctx context.Context, tx *sql.Tx, source ExecutionRequest, id WorkID, run string) (ExecutionDispatch, error) {
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT origin FROM flow_executions WHERE project=? AND id=? AND workflow_id=? AND work_unit=?`, source.Project, run, source.WorkflowRun, id).Scan(&raw); err != nil {
		return ExecutionDispatch{}, err
	}
	var q ExecutionRequest
	if err := json.Unmarshal(raw, &q); err != nil {
		return ExecutionDispatch{}, err
	}
	if q.Project != source.Project || q.RunID != run || q.Goal != source.Goal || q.Task != source.Task || q.WorkflowRun != source.WorkflowRun || q.WorkUnit != id {
		return ExecutionDispatch{}, ErrStaleRun
	}
	return DispatchIdentity(q), nil
}
