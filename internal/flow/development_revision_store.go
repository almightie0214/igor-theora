package flow

import (
	"context"
	"database/sql"
)

// Accepted typed results register their source-linked successors in the same
// transaction. Existing work definitions and execution origins are never copied.
func persistDevelopmentRevision(ctx context.Context, tx *sql.Tx, q ExecutionRequest, b GoalBundle, p DevelopmentExpansionPlan) error {
	g := lineageTask(b, q.Task).Workflow
	if g.WorkflowRun != q.WorkflowRun {
		return ErrStaleRun
	}
	g = registeredSpecification(g, q.WorkflowRun)
	if err := persistRegisteredWork(ctx, tx, q.Project, q.Task, g); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE flow_workflows SET specification=? WHERE project=? AND id=?`, canonicalJSON(g), q.Project, q.WorkflowRun); err != nil {
		return err
	}
	return retireDevelopmentNodes(ctx, tx, q.Project, g, p)
}

func retireDevelopmentNodes(ctx context.Context, tx *sql.Tx, project ProjectKey, g WorkflowSpecification, p DevelopmentExpansionPlan) error {
	for _, id := range p.ReplaceUnits {
		if _, err := tx.ExecContext(ctx, `UPDATE flow_work_progress SET state='skipped',reason=? WHERE project=? AND workflow_id=?  AND id=?`, canonicalJSON([]DecisionReason{{Code: p.ReplaceReason, SourceWork: p.Source}}), project, g.WorkflowRun, id); err != nil {
			return err
		}
	}
	// Publish waits for trusted readiness. Preserve a sibling's sealed readiness;
	// ordinary expansion cannot revoke it or reopen retired/unknown-effect leaves.
	// A parked business outcome also parks pending nodes in its source branch.
	if g.Development == nil {
		return nil
	}
	source, _ := developmentBinding(g, p.Source)
	for _, binding := range g.Development.Units {
		if binding.Stage != DevelopmentPublish && (p.TaskState != TaskParked || binding.BranchID != source.BranchID) {
			continue
		}
		preserve, err := preserveIntegrationReadiness(ctx, tx, project, g, binding)
		if err != nil {
			return err
		}
		if preserve {
			continue
		}
		if _, err := tx.ExecContext(ctx, `UPDATE flow_work_progress SET state='parked',reason=? WHERE project=? AND workflow_id=?  AND id=? AND state IN ('pending','parked')`, canonicalJSON([]DecisionReason{{Code: p.ParkReason, SourceWork: p.Source}}), project, g.WorkflowRun, binding.ID); err != nil {
			return err
		}
	}
	return nil
}
