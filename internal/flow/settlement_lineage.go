package flow

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
)

// Fresh dispatch acceptance requires current running work. Native owner
// reconciliation authenticates the same fixed lineage without a new dispatch.
func settlementLineage(ctx context.Context, tx *sql.Tx, q ExecutionRequest, s DecisionSnapshot) (ExecutionRequest, WorkUnit, error) {
	progress := s.Units[q.WorkUnit]
	if progress.State != WorkRunning || progress.ActiveRun != q.RunID {
		return q, WorkUnit{}, ErrStaleRun
	}
	return authenticatedWorkLineage(ctx, tx, q, s)
}

func authenticatedWorkLineage(ctx context.Context, tx *sql.Tx, q ExecutionRequest, s DecisionSnapshot) (ExecutionRequest, WorkUnit, error) {
	if s.Units[q.WorkUnit].retryRun != q.RunID {
		return q, WorkUnit{}, ErrStaleRun
	}
	u, err := readWorkUnit(ctx, tx, q.Project, q.WorkflowRun, q.WorkUnit)
	if err != nil {
		return q, WorkUnit{}, err
	}
	origin, err := authenticateExecutionOriginMaterial(ctx, tx, q, u)
	if err != nil {
		return q, WorkUnit{}, err
	}
	q.TaskGraph = origin.TaskGraph
	task := lineageTask(s.Bundle, q.Task)
	if task.Workflow.WorkflowRun != q.WorkflowRun {
		return q, WorkUnit{}, ErrStaleRun
	}
	if b, ok := developmentBinding(task.Workflow, q.WorkUnit); ok && b.Retired {
		return q, WorkUnit{}, ErrStaleRun
	}
	if !reflect.DeepEqual(lineageNode(task.Workflow, q.WorkUnit), u) {
		return q, WorkUnit{}, ErrStaleRun
	}
	var declared []byte
	if err = tx.QueryRowContext(ctx, `SELECT requirements FROM flow_work_units WHERE project=? AND workflow_id=? AND id=?`, q.Project, q.WorkflowRun, q.WorkUnit).Scan(&declared); err != nil {
		return q, WorkUnit{}, err
	}
	if !bytes.Equal(declared, canonicalJSON(runIncoming(task.Workflow, q.WorkUnit))) {
		return q, WorkUnit{}, ErrStaleRun
	}
	d, err := incomingDecision(task.Workflow, u, s.Units, q.Project)
	if err != nil {
		return q, WorkUnit{}, err
	}
	if len(d.Reasons) != 0 || !reflect.DeepEqual(d.Inputs, origin.Inputs) {
		return q, WorkUnit{}, ErrStaleRun
	}
	q.Inputs, q.ExecutorKey, q.Policy = origin.Inputs, u.ExecutorKey, origin.Policy
	return q, u, nil
}

func authenticateExecutionOriginMaterial(ctx context.Context, tx *sql.Tx, q ExecutionRequest, u WorkUnit) (ExecutionRequest, error) {
	var origin ExecutionRequest
	var raw, inputs, policy []byte
	err := tx.QueryRowContext(ctx, `SELECT origin,fixed_inputs,fixed_policy FROM flow_executions WHERE project=? AND id=?`, q.Project, q.RunID).Scan(&raw, &inputs, &policy)
	if err != nil {
		return origin, err
	}
	if err = json.Unmarshal(raw, &origin); err != nil {
		return origin, err
	}
	if origin.WorkflowRun != q.WorkflowRun || origin.WorkUnit != q.WorkUnit || u.Policy == nil {
		return origin, ErrStaleRun
	}
	if *u.Policy != origin.Policy || u.ExecutorKey != origin.ExecutorKey {
		return origin, ErrStaleRun
	}
	if !bytes.Equal(inputs, canonicalJSON(origin.Inputs)) || !bytes.Equal(policy, canonicalJSON(origin.Policy)) {
		return origin, ErrStaleRun
	}
	return origin, nil
}

func lineageTask(b GoalBundle, id TaskID) Task {
	for _, task := range b.Tasks {
		if task.ID == id {
			return task
		}
	}
	return Task{}
}

func lineageNode(g WorkflowSpecification, id WorkID) WorkUnit {
	for _, node := range g.Units {
		if node.ID == id {
			return node
		}
	}
	return WorkUnit{}
}

func runIncoming(g WorkflowSpecification, id WorkID) []WorkDependency {
	var out []WorkDependency
	for _, d := range g.Requirements {
		if d.To == id {
			out = append(out, d)
		}
	}
	return sortValues(out)
}
