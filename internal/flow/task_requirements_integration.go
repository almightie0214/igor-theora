package flow

import (
	"context"
	"database/sql"
	"slices"
)

// An adopted amendment retires the old candidate, including its scheduling turn.
// Reuse the integration owner's effect checks and durable release receipt in the
// adoption transaction; no historical result or unknown effect is rewritten.
func settleRequirementsReservations(ctx context.Context, tx *sql.Tx, rt *runtimeState, p TaskRequirementsPreview, g WorkflowSpecification) error {
	rows, err := tx.QueryContext(ctx, `SELECT identity,integration_git_target_key,prepare_work FROM flow_integration_queue
 WHERE project=? AND goal_id=? AND task_id=? AND workflow_id=? AND reserved=1
 AND NOT EXISTS(SELECT 1 FROM flow_integration_releases x WHERE x.reservation=identity)`, p.Project, p.Goal, p.Task, p.WorkflowRun)
	if err != nil {
		return err
	}
	defer rows.Close()
	var entries []IntegrationEntry
	for rows.Next() {
		e := IntegrationEntry{Project: p.Project}
		if err = rows.Scan(&e.Identity, &e.IntegrationGitTargetKey, &e.Prepare); err != nil {
			return err
		}
		entries = append(entries, e)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if err = rows.Close(); err != nil {
		return err
	}
	for _, e := range entries {
		i := slices.IndexFunc(p.Sources, func(source WorkRecoveryBinding) bool { return source.SourceWork == string(e.Prepare) })
		if i < 0 || p.Sources[i].SourceRun == "" {
			return ErrIntegrationSettlement
		}
		receipt, err := integrationReservationEffects(ctx, tx, rt, e, g)
		if err != nil {
			return err
		}
		if !receipt.Released || len(receipt.Quarantined) != 0 {
			return ErrIntegrationReconciliationRequired
		}
		if err = persistIntegrationReservationSettlement(ctx, tx, p.Project, e, p.Sources[i].SourceRun, receipt); err != nil {
			return err
		}
	}
	return nil
}
