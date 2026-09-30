package flow

import (
	"context"
	"database/sql"
	"errors"
)

// Filter before physical-resource selection so an occupied target does not block
// unrelated implementation work or another target in the same frontier.
func integrationReadyClaims(ctx context.Context, tx *sql.Tx, b GoalBundle, ready []WorkDecision) ([]WorkDecision, map[WorkID]*IntegrationEntry, error) {
	var allowed []WorkDecision
	entries := make(map[WorkID]*IntegrationEntry)
	for _, n := range ready {
		entry, ok, err := integrationClaimEntry(ctx, tx, lineageTask(b, n.Task), b.Project, n.WorkUnit)
		if err != nil {
			return nil, nil, err
		}
		if ok {
			allowed = append(allowed, n)
			entries[n.WorkUnit] = entry
		}
	}
	return allowed, entries, nil
}

func integrationClaimEntry(ctx context.Context, tx *sql.Tx, t Task, project ProjectKey, node WorkID) (*IntegrationEntry, bool, error) {
	binding, managed := developmentBinding(t.Workflow, node)
	if !managed {
		return nil, true, nil
	}
	switch binding.Stage {
	case DevelopmentPrepare, DevelopmentGate, DevelopmentReview, DevelopmentPublish:
	default:
		return nil, true, nil
	}
	var e IntegrationEntry
	// A reserved owner cannot be preempted, even when parked or its effects are
	// unknown. Unreserved historical waiters must still have a pending Prepare
	// in the current revision; keeping their rows preserves accepted queue order.
	err := tx.QueryRowContext(ctx, `SELECT identity,integration_git_target_key,project,goal_id,task_id,workflow_id,prepare_work,branch_id,round,priority,ready_sequence,reserved
 FROM flow_integration_queue q WHERE integration_git_target_key=? AND NOT EXISTS(SELECT 1 FROM flow_integration_releases x WHERE x.reservation=q.identity) AND (reserved=1 OR EXISTS(
 SELECT 1 FROM flow_tasks t JOIN flow_work_records n ON n.project=t.project AND n.task_id=t.id
 AND n.workflow_id=t.workflow_id
 WHERE t.project=q.project AND t.id=q.task_id AND t.goal_id=q.goal_id
 AND n.workflow_id=q.workflow_id AND n.id=q.prepare_work AND n.state='pending'))
 ORDER BY reserved DESC,priority DESC,ready_sequence,identity LIMIT 1`, t.Workflow.Development.IntegrationGitTargetKey).Scan(&e.Identity, &e.IntegrationGitTargetKey, &e.Project, &e.Goal, &e.Task, &e.WorkflowRun, &e.Prepare, &e.BranchID, &e.Round, &e.Priority, &e.ReadySequence, &e.Reserved)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if !integrationOwnsStage(e, project, t, binding) {
		return nil, false, nil
	}
	return &e, true, nil
}

// This pure predicate never grants a later stage admission without the same
// round's durable reservation. The ordinary frontier still validates all inputs.
func integrationOwnsStage(e IntegrationEntry, p ProjectKey, t Task, n DevelopmentWorkBinding) bool {
	if e.Project != p || e.Task != t.ID || e.WorkflowRun != t.Workflow.WorkflowRun || e.BranchID != n.BranchID || e.Round != n.Round {
		return false
	}
	prepare, ok := integrationAttemptPrepare(t.Workflow, integrationIncoming(t.Workflow), n)
	if !ok || prepare.ID != e.Prepare {
		return false
	}
	return n.Stage == DevelopmentPrepare || e.Reserved
}

func reserveIntegrationClaim(ctx context.Context, tx *sql.Tx, e *IntegrationEntry) error {
	if e == nil || e.Reserved {
		return nil
	}
	result, err := tx.ExecContext(ctx, "UPDATE flow_integration_queue SET reserved=1 WHERE identity=? AND reserved=0", e.Identity)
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
	e.Reserved = true
	return nil
}
