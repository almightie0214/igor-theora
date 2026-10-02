package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

func loadClaimSnapshot(ctx context.Context, tx *sql.Tx, c ClaimCommand) (DecisionSnapshot, DecisionObservation, error) {
	s := DecisionSnapshot{Units: make(map[WorkID]WorkSnapshot)}
	var o DecisionObservation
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
	current, err := readCurrentTaskSpecifications(ctx, tx, c.Project, c.Goal)
	if err != nil {
		return s, o, err
	}
	for i := range s.Bundle.Tasks {
		g, found := current[s.Bundle.Tasks[i].ID]
		if !found {
			return s, o, sql.ErrNoRows
		}
		s.Bundle.Tasks[i].Workflow = g
	}
	rows, err := tx.QueryContext(ctx, `SELECT n.id,n.state,COALESCE(n.accepted_run_id,''),n.retry_delay_ns,
 CASE WHEN r.state IN ('running','observed') THEN COALESCE(n.current_execution,'') ELSE '' END,
 n.current_execution IS NOT NULL,COALESCE(n.current_execution,''),COALESCE(x.source_work,''),
 CASE WHEN n.state='pending' AND EXISTS(SELECT 1 FROM flow_investigations i JOIN flow_work_progress analysis ON analysis.project=i.project AND analysis.workflow_id=n.workflow_id AND analysis.id=json_extract(i.analysis,'$.WorkUnit') WHERE i.project=n.project AND i.source=n.current_execution AND analysis.state IN ('parked','failed')) THEN 'investigation_recovery_required' ELSE '' END
 FROM flow_work_records n JOIN flow_tasks t ON t.project=n.project AND t.id=n.task_id AND t.workflow_id=n.workflow_id
 LEFT JOIN flow_execution_records r ON r.project=n.project AND r.id=n.current_execution
 LEFT JOIN flow_work_exclusions x ON x.project=n.project AND x.workflow_id=n.workflow_id AND x.id=n.id
 WHERE t.project=? AND t.goal_id=?`, c.Project, c.Goal)
	if err != nil {
		return s, o, err
	}
	defer rows.Close()
	for rows.Next() {
		var id WorkID
		var n WorkSnapshot
		if err = rows.Scan(&id, &n.State, &n.AcceptedRun, &n.RetryNotBefore, &n.ActiveRun, &n.HasHistory, &n.retryRun, &n.ExclusionSource, &n.HoldReason); err != nil {
			return s, o, err
		}
		s.Units[id] = n
	}
	if err = rows.Err(); err != nil {
		return s, o, err
	}
	if err = rows.Close(); err != nil {
		return s, o, err
	}
	if err = loadAcceptedOutputs(ctx, tx, &s); err != nil {
		return s, o, err
	}
	return s, o, nil
}

// prepareClaim selects a deterministic non-conflicting candidate from the same
// snapshot that will persist its slot and resources. Waits never edit graph edges.
func prepareClaim(ctx context.Context, tx *sql.Tx, c ClaimCommand, scopes map[WorkID]ExecutionResources, rt *runtimeState) (ExecutionRequest, string, error) {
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
	s, o, err := loadClaimSnapshot(ctx, tx, c)
	if err != nil {
		return request, "", err
	}
	scope, reason, err := scopeClaimAdmission(ctx, tx, c.Project)
	if err != nil || reason != "" {
		return request, reason, err
	}
	// Transferring an expired owner reuses its existing slot and policy.
	if resumed, found, err := prepareResumedClaim(ctx, tx, c, scope, rt); found || err != nil {
		return resumed, "", err
	}
	if reason != "" {
		return request, reason, nil
	}
	return prepareFreshClaim(ctx, tx, c, scopes, rt, s, o, scope)
}

func prepareFreshClaim(ctx context.Context, tx *sql.Tx, c ClaimCommand, scopes map[WorkID]ExecutionResources, rt *runtimeState, s DecisionSnapshot, o DecisionObservation, scope ExecutionScopeReceipt) (ExecutionRequest, string, error) {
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
	included, reason, err := scopeClaimCandidates(ctx, tx, scope, s.Bundle, ready)
	if err != nil || reason != "" {
		return request, reason, err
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
	request.Resources = scopes[next.WorkUnit]
	if handoff != nil {
		request.Resources = handoff.Resources
	}
	request.Integration = integrations[next.WorkUnit]
	request.Handoff = handoff
	err = reserveIntegrationClaim(ctx, tx, request.Integration)
	return request, "", err
}

func persistClaim(ctx context.Context, tx *sql.Tx, r *ExecutionRequest, p RuntimePolicy, now time.Time) error {
	if err := ensureWorkflowClaim(ctx, tx, r); err != nil {
		return fmt.Errorf("registered work claim: %w", err)
	}
	if r.ResumeExisting {
		return persistResumedClaim(ctx, tx, *r, p, now)
	}
	source, err := preservedSourceExecutionBinding(ctx, tx, r.Project, r.WorkflowRun)
	if err != nil {
		return err
	}
	r.PreservedSource = source
	_, err = tx.ExecContext(ctx, `INSERT INTO flow_executions(project,id,workflow_id,work_unit,task_graph_id,task_graph_revision,epoch,claim_token,fixed_inputs,fixed_policy,replay_class,origin) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, r.Project, r.RunID, r.WorkflowRun, r.WorkUnit, r.TaskGraph.ID, r.TaskGraph.Revision, r.Epoch, r.ClaimToken, canonicalJSON(r.Inputs), canonicalJSON(r.Policy), r.ReplayClass, canonicalJSON(*r))
	if err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `UPDATE flow_work_progress SET state='running',current_execution=?,reason=? WHERE project=? AND workflow_id=? AND id=? AND state='pending'`, r.RunID, canonicalJSON([]DecisionReason{{Code: "claimed"}}), r.Project, r.WorkflowRun, r.WorkUnit)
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
	_, err = tx.ExecContext(ctx, `INSERT INTO flow_claims VALUES(?,?,?,?,'active',?,?)`, r.Project, r.RunID, r.Epoch, r.ClaimToken, int64(p.LeaseDuration), now.UTC().Format(time.RFC3339Nano))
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
	if err != nil {
		return err
	}
	return persistCurrentExecution(ctx, tx, *r)
}
