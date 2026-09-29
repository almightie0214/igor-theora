package flow

import (
	"context"
	"database/sql"
)

// validateAnalysisSource is shared by common Investigation application and the
// read-only owner-facts query. It authenticates the original parked Prepare and
// rejects running/unknown work on the same branch.
func validateAnalysisSource(n IntegrationConflictNotification, g WorkflowSpecification, s DevelopmentExpansionSnapshot) error {
	binding, ok := developmentBinding(g, n.WorkUnit)
	if !ok || binding.Retired || binding.Stage != DevelopmentPrepare {
		return ErrConflictAnalysis
	}
	sourceFound := false
	for _, node := range s.Units {
		if node.BranchID != binding.BranchID {
			continue
		}
		if node.EffectState != "settled" || node.State == WorkRunning {
			return ErrConflictAnalysis
		}
		if node.ID == n.WorkUnit {
			sourceFound = node.RunID == n.RunID && node.State == WorkParked
		}
	}
	if !sourceFound {
		return ErrConflictAnalysis
	}
	return nil
}

func validateAnalysisEffects(ctx context.Context, tx *sql.Tx, n IntegrationConflictNotification, g WorkflowSpecification) error {
	var count int
	// A conflict receipt never settles effect ownership. Inspect durable target
	// intent/quarantine plus the source's normalized observation on every apply.
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM flow_integration_intents i JOIN flow_integration_queue q ON q.identity=i.reservation LEFT JOIN flow_integration_settlements s ON s.intent=i.identity WHERE q.identity=? AND s.intent IS NULL`, n.Reservation).Scan(&count); err != nil {
		return err
	}
	if count != 0 {
		return ErrConflictAnalysis
	}
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM flow_claims s JOIN flow_execution_records r ON r.project=s.project AND r.id=s.run_id WHERE r.project=? AND r.workflow_id=?`, n.Project, g.WorkflowRun).Scan(&count); err != nil {
		return err
	}
	if count != 0 {
		return ErrConflictAnalysis
	}
	var protected bool
	if err := tx.QueryRowContext(ctx, `SELECT (reserved OR EXISTS(SELECT 1 FROM flow_integration_releases x WHERE x.reservation=flow_integration_queue.identity)) FROM flow_integration_queue WHERE identity=? AND project=? AND task_id=? AND integration_git_target_key=? AND prepare_work=?`, n.Reservation, n.Project, n.Task, n.IntegrationGitTargetKey, n.WorkUnit).Scan(&protected); err != nil {
		return err
	}
	if !protected {
		return ErrConflictAnalysis
	}
	return nil
}

func validateConflictAnalysisGraph(g WorkflowSpecification) error {
	if err := validateConflictRepairGraph(g); err != nil {
		return err
	}
	if g.Development == nil || g.Development.ConflictAnalysis == nil {
		return nil
	}
	p := g.Development.ConflictAnalysis
	if !validIntegrationKey(p.ExecutorKey) || !validIntegrationKey(p.BudgetReference) || p.MaxAnalyses == 0 {
		return ErrConflictAnalysis
	}
	return validatePolicy(&p.Retry, "conflict_analysis.retry")
}
