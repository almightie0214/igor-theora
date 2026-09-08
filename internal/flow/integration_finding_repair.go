package flow

import (
	"context"
	"database/sql"
)

// Accepted findings finish the old candidate path. Release its scheduling turn
// atomically with Fix installation; fresh Prepare joins normal readiness order
// after Fix completes. A result never proves other retained effects safe.
func releaseIntegrationFindingRound(ctx context.Context, tx *sql.Tx, q ExecutionRequest, c SettleCommand, b GoalBundle, p DevelopmentExpansionPlan) error {
	if len(p.AddNodes) == 0 || (c.Outcome != string(DevelopmentChangesRequested) && c.Outcome != string(DevelopmentGateViolation)) {
		return nil
	}
	g := lineageTask(b, q.Task).Graph
	if g.Development.IntegrationTarget == "" {
		return nil
	}
	source, _ := developmentBinding(g, q.Node)
	var e IntegrationEntry
	e.Project, e.Target = q.Project, g.Development.IntegrationTarget
	err := tx.QueryRowContext(ctx, `SELECT identity FROM flow_integration_queue WHERE project=? AND goal_id=? AND task_id=? AND graph_id=? AND target=? AND branch_id=? AND round=? AND reserved=1`, q.Project, q.Goal, q.Task, g.Revision.ID, e.Target, source.BranchID, source.Round).Scan(&e.Identity)
	if err != nil {
		return err
	}
	out, err := integrationReservationEffects(ctx, tx, e, g)
	if err != nil {
		return err
	}
	if !out.Released {
		return ErrIntegrationReconciliationRequired
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO flow_integration_releases(reservation,source_run,evidence) VALUES(?,?,?)", e.Identity, q.RunID, canonicalJSON(out)); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE flow_integration_queue SET reserved=0 WHERE identity=?", e.Identity)
	return err
}
