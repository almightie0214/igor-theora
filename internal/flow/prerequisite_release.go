package flow

import (
	"context"
	"database/sql"
)

func activatePrerequisiteNodes(ctx context.Context, tx *sql.Tx, source PrerequisiteSource, applied PrerequisiteReceipt) error {
	q := ExecutionRequest{Project: source.Project, Goal: source.Goal, Task: source.Task, WorkUnit: source.WorkUnit, RunID: source.Run}
	_, g, _, err := loadDevelopmentSnapshot(ctx, tx, q)
	if err != nil {
		return err
	}
	var successor WorkID
	for _, u := range g.Units {
		if u.SourceWork == source.WorkUnit && u.PrerequisiteContinuation != nil && u.PrerequisiteContinuation.WorkUnit == applied.WorkUnit {
			successor = u.ID
		}
	}
	if successor == "" {
		return ErrPrerequisite
	}
	for _, id := range []WorkID{successor, applied.WorkUnit} {
		result, err := tx.ExecContext(ctx, `UPDATE flow_work_progress SET state='pending',retry_delay_ns=0,reason=? WHERE project=? AND workflow_id=?  AND id=? AND state IN ('pending','parked')`, canonicalJSON([]DecisionReason{{Code: "prerequisite_dependencies_restored"}}), source.Project, g.WorkflowRun, id)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil || count != 1 {
			if err != nil {
				return err
			}
			return ErrPrerequisite
		}
	}
	q.WorkflowRun = g.WorkflowRun
	return settleProjections(ctx, tx, q)
}
