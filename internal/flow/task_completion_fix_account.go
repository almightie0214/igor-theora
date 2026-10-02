package flow

import (
	"context"
	"database/sql"
	"encoding/json"
)

// A Fix can stop before Studio admission. Its accepted assignment still binds
// the implementation account; absence of a Fix manifest cannot create a budget.
func taskCompletionFixAccountingSource(ctx context.Context, tx *sql.Tx, c TaskCompletionRecoveryCommand, g WorkflowSpecification) (WorkID, error) {
	binding, ok := developmentBinding(g, c.SourceWork)
	if !ok || binding.Stage != DevelopmentFix {
		return "", nil
	}
	q := ExecutionRequest{Project: c.Project, Goal: c.Goal, Task: c.Task, WorkflowRun: g.WorkflowRun, WorkUnit: c.SourceWork, RunID: c.SourceRun}
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT fixed_inputs FROM flow_execution_records WHERE project=? AND workflow_id=? AND work_unit=? AND id=?`, q.Project, q.WorkflowRun, q.WorkUnit, q.RunID).Scan(&raw); err != nil {
		return "", err
	}
	if err := json.Unmarshal(raw, &q.Inputs); err != nil {
		return "", err
	}
	material, err := readClaimInputs(ctx, tx, q, ClaimMaterial{WorkUnit: lineageNode(g, q.WorkUnit)})
	if err != nil {
		return "", err
	}
	a, err := DecodeFixAssignment(material.Inputs["assignment"].Payload)
	if err != nil {
		return "", err
	}
	if err = authenticateRecoveryFixAssignment(ctx, tx, q, g, binding, material, a); err != nil {
		return "", err
	}
	var source WorkID
	err = tx.QueryRowContext(ctx, `SELECT r.work_unit FROM flow_execution_records r JOIN flow_workflows w ON w.project=r.project AND w.id=r.workflow_id WHERE r.project=? AND r.workflow_id=? AND r.id=? AND w.goal_id=? AND w.task_id=? AND r.state='succeeded'`, q.Project, q.WorkflowRun, a.Lineage.PreviousExecution, q.Goal, q.Task).Scan(&source)
	if err == nil && source == q.WorkUnit {
		return "", ErrInvalidResult
	}
	return source, err
}

func authenticateRecoveryFixAssignment(ctx context.Context, tx *sql.Tx, q ExecutionRequest, g WorkflowSpecification, binding DevelopmentWorkBinding, material ClaimMaterial, a FixAssignment) error {
	l := a.Lineage
	implementation := material.Inputs["implementation"]
	if l.Project != string(q.Project) || l.Goal != string(q.Goal) || l.Task != string(q.Task) || l.FinalizationExecution != implementation.Binding.ProducerRun || l.ImplementationDigest != implementation.Digest || a.Round != binding.Round {
		return ErrInvalidResult
	}
	if a.Conflict != nil {
		return authenticateConflictFixSource(ctx, tx, q, g, binding, material, a)
	}
	return authenticateReviewOrGateFix(ctx, tx, q, g, binding, material, a)
}
