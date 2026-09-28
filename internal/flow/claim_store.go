package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

func loadClaimSnapshot(ctx context.Context, tx *sql.Tx, c ClaimCommand, capacity int) (DecisionSnapshot, DecisionObservation, error) {
	s := DecisionSnapshot{Nodes: make(map[NodeID]NodeSnapshot)}
	o := DecisionObservation{Capacity: capacity}
	var data []byte
	err := tx.QueryRowContext(ctx, `SELECT g.definition FROM flow_goals o JOIN flow_graphs g ON g.project=o.project AND g.id=o.graph_id AND g.revision=o.graph_revision WHERE o.project=? AND o.id=?`, c.Project, c.Goal).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return s, o, ErrNotFound
	}
	if err != nil {
		return s, o, err
	}
	if err = json.Unmarshal(data, &s.Bundle); err != nil {
		return s, o, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT n.id,n.state,COALESCE(n.accepted_run_id,''),n.retry_delay_ns,
 COALESCE((SELECT id FROM flow_runs r WHERE r.project=n.project AND r.graph_id=n.graph_id AND r.graph_revision<=n.graph_revision AND r.node_id=n.id AND r.state IN ('running','observed')),''),
 EXISTS(SELECT 1 FROM flow_runs r WHERE r.project=n.project AND r.graph_id=n.graph_id AND r.graph_revision<=n.graph_revision AND r.node_id=n.id),
 COALESCE((SELECT id FROM flow_runs r WHERE r.project=n.project AND r.graph_id=n.graph_id AND r.graph_revision<=n.graph_revision AND r.node_id=n.id ORDER BY graph_revision DESC,ordinal DESC LIMIT 1),'')
 FROM flow_nodes n JOIN flow_tasks t ON t.project=n.project AND t.id=n.task_id AND t.graph_id=n.graph_id AND t.graph_revision=n.graph_revision WHERE t.project=? AND t.goal_id=?`, c.Project, c.Goal)
	if err != nil {
		return s, o, err
	}
	defer rows.Close()
	for rows.Next() {
		var id NodeID
		var n NodeSnapshot
		if err := rows.Scan(&id, &n.State, &n.AcceptedRun, &n.RetryNotBefore, &n.ActiveRun, &n.HasHistory, &n.retryRun); err != nil {
			return s, o, err
		}
		s.Nodes[id] = n
	}
	if err := rows.Err(); err != nil {
		return s, o, err
	}
	if err := rows.Close(); err != nil {
		return s, o, err
	}
	if err := loadAcceptedOutputs(ctx, tx, &s); err != nil {
		return s, o, err
	}
	o.ActiveSlots, err = activeExecutionSlots(ctx, tx, "", "", 0)
	if err != nil {
		return s, o, err
	}
	err = tx.QueryRowContext(ctx, `SELECT count(*) FROM flow_slots WHERE state='quarantined'`).Scan(&o.QuarantinedSlots)
	return s, o, err
}

// prepareClaim selects a deterministic non-conflicting candidate from the same
// snapshot that will persist its slot and resources. Waits never edit graph edges.
func prepareClaim(ctx context.Context, tx *sql.Tx, c ClaimCommand, scopes map[NodeID]ExecutionResources, rt *runtimeState) (ExecutionRequest, string, error) {
	var request ExecutionRequest
	blockers, err := loadEffectiveExecutionHolds(ctx, tx, ExecutionTarget{Project: c.Project, Goal: c.Goal})
	if err != nil {
		return request, "", err
	}
	if len(blockers) != 0 {
		return request, "execution_held", nil
	}
	if reason, err := executionPauseAdmission(ctx, tx, c.Project); err != nil || reason != "" {
		return request, reason, err
	}
	s, o, err := loadClaimSnapshot(ctx, tx, c, rt.policy.Capacity)
	if err != nil {
		return request, "", err
	}
	scope, policy, reason, err := scopeClaimAdmission(ctx, tx, c.Project)
	if err != nil || reason != "" && reason != "capacity_wait" {
		return request, reason, err
	}
	// Transferring an expired owner reuses its existing slot and policy.
	if resumed, found, err := prepareResumedClaim(ctx, tx, c, scope, rt); found || err != nil {
		return resumed, "", err
	}
	if reason != "" {
		return request, reason, nil
	}
	return prepareFreshClaim(ctx, tx, c, scopes, rt, s, o, scope, policy)
}

func prepareFreshClaim(ctx context.Context, tx *sql.Tx, c ClaimCommand, scopes map[NodeID]ExecutionResources, rt *runtimeState, s DecisionSnapshot, o DecisionObservation, scope ExecutionScopeReceipt, policy ExecutionPolicyReceipt) (ExecutionRequest, string, error) {
	var request ExecutionRequest
	rt.observeRetries(&s)
	d, err := DecideFrontier(c.Project, c.Goal, s, o)
	if err != nil {
		return request, "", err
	}
	ready, heldCount, err := filterExecutionHeldCandidates(ctx, tx, c.Project, c.Goal, d.Ready)
	if err != nil {
		return request, "", err
	}
	if len(d.Ready) != 0 && len(ready) == 0 && heldCount != 0 {
		return request, "execution_held", nil
	}
	included, reason := scopeClaimCandidates(scope, c.Goal, ready, o)
	if reason != "" {
		return request, reason, nil
	}
	ready, integrations, err := integrationReadyClaims(ctx, tx, s.Bundle, included)
	if err != nil {
		return request, "", err
	}
	if len(ready) == 0 {
		return request, "integration_wait", nil
	}
	held, err := loadExecutionResources(ctx, tx)
	if err != nil {
		return request, "", err
	}
	next, handoff, available, err := selectClaimResource(ctx, tx, c.Project, s.Bundle, ready, scopes, held)
	if err != nil {
		return request, "", err
	}
	if !available {
		return request, "resource_wait", nil
	}
	request, err = newExecutionRequest(s.Bundle, next, rt.epoch, c.ReplayClass)
	if err != nil {
		return request, "", err
	}
	request.ScopeRevision = scope.Revision
	request.ExecutionPolicy = policy
	request.Resources = scopes[next.Node]
	if handoff != nil {
		request.Resources = handoff.Resources
	}
	request.Integration = integrations[next.Node]
	request.Handoff = handoff
	err = reserveIntegrationClaim(ctx, tx, request.Integration)
	return request, "", err
}

func persistClaim(ctx context.Context, tx *sql.Tx, r *ExecutionRequest, p RuntimePolicy, now time.Time) error {
	if r.ResumeExisting {
		return persistResumedClaim(ctx, tx, *r, p, now)
	}
	g := r.ExecutionGraph
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(max(ordinal),0)+1 FROM flow_runs WHERE project=? AND graph_id=? AND graph_revision=? AND node_id=?`, r.Project, g.ID, g.Revision, r.Node).Scan(&r.Ordinal)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO flow_runs(project,id,graph_id,graph_revision,node_id,task_graph_id,task_graph_revision,ordinal,epoch,claim_token,state,fixed_inputs,fixed_policy,replay_class) VALUES(?,?,?,?,?,?,?,?,?,?,'running',?,?,?)`, r.Project, r.RunID, g.ID, g.Revision, r.Node, r.TaskGraph.ID, r.TaskGraph.Revision, r.Ordinal, r.Epoch, r.ClaimToken, canonicalJSON(r.Inputs), canonicalJSON(r.Policy), r.ReplayClass)
	if err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `UPDATE flow_nodes SET state='running',reason=? WHERE project=? AND graph_id=? AND graph_revision=? AND id=? AND state='pending'`, canonicalJSON([]DecisionReason{{Code: "claimed"}}), r.Project, g.ID, g.Revision, r.Node)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return ErrStaleRun
	}
	slot, err := availableSlot(ctx, tx)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO flow_slots VALUES(?,?,?, ?,?,'active',?,?)`, slot, r.Project, r.RunID, r.Epoch, r.ClaimToken, int64(p.LeaseDuration), now.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO flow_execution_resources VALUES(?,?,?)", r.Project, r.RunID, canonicalJSON(r.Resources)); err != nil {
		return err
	}
	if err = consumeDevelopmentHandoff(ctx, tx, *r); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE flow_tasks SET state='active' WHERE project=? AND id=?", r.Project, r.Task); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE flow_goals SET state='active' WHERE project=? AND id=?", r.Project, r.Goal)
	return err
}
func availableSlot(ctx context.Context, tx *sql.Tx) (int, error) {
	var slot int
	err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(slot),0)+1 FROM flow_slots").Scan(&slot)
	return slot, err
}
