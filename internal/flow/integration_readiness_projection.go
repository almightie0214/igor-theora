package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
)

// Pending is the failure owner's admission-eligible state, including a safe
// retry's delay. Diagnostics such as retry_wait are not readiness authority.
// Never resurrect parked unknown effects or a retired leaf from an old receipt.
func preserveIntegrationReadiness(ctx context.Context, tx *sql.Tx, project ProjectKey, g ExecutionGraph, binding DevelopmentNodeBinding) (bool, error) {
	if binding.Stage != DevelopmentPublish || binding.Retired || !slices.Contains(g.CompletionNodes, binding.ID) {
		return false, nil
	}
	prepare, ok := integrationAttemptPrepare(g, integrationIncoming(g), binding)
	if !ok {
		return false, nil
	}
	var state NodeState
	err := tx.QueryRowContext(ctx, "SELECT state FROM flow_nodes WHERE project=? AND graph_id=? AND graph_revision=? AND id=?", project, g.Revision.ID, g.Revision.Revision, binding.ID).Scan(&state)
	if err != nil || state != NodePending {
		return false, err
	}
	observed, err := observeDevelopmentNode(ctx, tx, project, g, binding, NodeSnapshot{State: state})
	if err != nil || observed.EffectState != "settled" {
		return false, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT e.evidence,q.identity,q.goal_id,q.task_id FROM flow_events e
 JOIN flow_integration_queue q ON q.project=e.project AND q.identity=e.entity_id
 WHERE e.project=? AND e.run_id IS NULL AND e.command_id IS NOT NULL
 AND q.graph_id=? AND q.integration_git_target_key=? AND q.prepare_node=? AND q.reserved=1
 AND NOT EXISTS(SELECT 1 FROM flow_integration_releases x WHERE x.reservation=q.identity)
 AND NOT EXISTS(SELECT 1 FROM flow_integration_intents i WHERE i.reservation=q.identity)`, project, g.Revision.ID, g.Development.IntegrationGitTargetKey, prepare.ID)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		var reservation string
		var goal GoalID
		var task TaskID
		if err := rows.Scan(&raw, &reservation, &goal, &task); err != nil {
			return false, err
		}
		var receipt IntegrationReadinessReceipt
		if err := json.Unmarshal(raw, &receipt); err != nil {
			return false, err
		}
		if readinessProjectionMatches(receipt.Command, project, goal, task, binding.ID, reservation, g.Revision) {
			return true, nil
		}
	}
	return false, rows.Err()
}

func readinessProjectionMatches(c ReadyIntegrationCommand, project ProjectKey, goal GoalID, task TaskID, node NodeID, reservation string, revision GraphRevision) bool {
	return c.Project == project && c.Goal == goal && c.Task == task && c.Node == node && c.Reservation == reservation && c.ExpectedRevision.ID == revision.ID && c.ExpectedRevision.Revision < revision.Revision
}
