package flow

import (
	"context"
	"database/sql"
)

// Only an authenticated common conflict Investigation can abandon the current
// Task execution. Historical Runs, artifacts and receipts remain unchanged.
func abandonIntegrationConflict(ctx context.Context, tx *sql.Tx, n IntegrationConflictNotification, g WorkflowSpecification) error {
	for _, unit := range g.Units {
		observed, err := observeDevelopmentNode(ctx, tx, n.Project, g, DevelopmentWorkBinding{ID: unit.ID}, WorkSnapshot{})
		if err != nil {
			return err
		}
		if observed.EffectState != "settled" {
			return ErrConflictRepair
		}
	}
	if err := validateAbandonEffects(ctx, tx, n, g); err != nil {
		return err
	}
	reasons := canonicalJSON([]DecisionReason{{Code: "integration_conflict_unrecoverable", SourceWork: n.WorkUnit}})
	if _, err := tx.ExecContext(ctx, `UPDATE flow_work_progress SET state=CASE WHEN id=? THEN 'failed' ELSE 'skipped' END,reason=? WHERE project=? AND workflow_id=? AND state IN ('pending','parked')`, n.WorkUnit, reasons, n.Project, g.WorkflowRun); err != nil {
		return err
	}
	// Reuse the ordinary lifecycle aggregator for Task/Goal failure and downstream
	// dependency handling. Do not manufacture a new result for the parked Run.
	return settleProjections(ctx, tx, ExecutionRequest{Project: n.Project, Goal: n.Goal, Task: n.Task, WorkUnit: n.WorkUnit, WorkflowRun: g.WorkflowRun, RunID: n.RunID})
}

func validateAbandonEffects(ctx context.Context, tx *sql.Tx, n IntegrationConflictNotification, g WorkflowSpecification) error {
	var pending bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM flow_execution_operations o JOIN flow_execution_records r ON r.project=o.project AND r.id=o.run_id WHERE r.project=? AND r.workflow_id=? AND o.state!='settled')`, n.Project, g.WorkflowRun).Scan(&pending)
	if err != nil {
		return err
	}
	if pending {
		return ErrConflictRepair
	}
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM flow_integration_queue q WHERE q.project=? AND q.task_id=? AND (q.reserved OR EXISTS(SELECT 1 FROM flow_integration_intents i LEFT JOIN flow_integration_settlements s ON s.intent=i.identity WHERE i.reservation=q.identity AND s.intent IS NULL)))`, n.Project, n.Task).Scan(&pending)
	if err != nil {
		return err
	}
	if pending {
		return ErrConflictRepair
	}
	return nil
}
