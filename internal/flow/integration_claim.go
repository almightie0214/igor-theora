package flow

import (
	"context"
	"database/sql"
	"errors"
)

// Filter before physical-resource selection so an occupied target does not block
// unrelated implementation work or another target in the same frontier.
func integrationReadyClaims(ctx context.Context, tx *sql.Tx, b GoalBundle, ready []NodeDecision) ([]NodeDecision, map[NodeID]*IntegrationEntry, error) {
	var allowed []NodeDecision
	entries := make(map[NodeID]*IntegrationEntry)
	for _, n := range ready {
		entry, ok, err := integrationClaimEntry(ctx, tx, lineageTask(b, n.Task), b.Project, n.Node)
		if err != nil {
			return nil, nil, err
		}
		if ok {
			allowed = append(allowed, n)
			entries[n.Node] = entry
		}
	}
	return allowed, entries, nil
}

func integrationClaimEntry(ctx context.Context, tx *sql.Tx, t Task, project ProjectKey, node NodeID) (*IntegrationEntry, bool, error) {
	if err := validateConflictAnalysisClaim(ctx, tx, t, project, node); err != nil {
		// Safety waits exclude only this candidate, not independent ready work.
		// Storage and integrity failures must still abort the claim transaction.
		if errors.Is(err, ErrConflictAnalysis) {
			return nil, false, nil
		}
		return nil, false, err
	}
	if err := validateConflictRepairClaim(ctx, tx, t, project, node); err != nil {
		if errors.Is(err, ErrConflictAnalysis) {
			return nil, false, nil
		}
		return nil, false, err
	}
	binding, managed := developmentBinding(t.Graph, node)
	if !managed || t.Graph.Development.IntegrationGitTargetKey == "" {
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
	err := tx.QueryRowContext(ctx, `SELECT identity,integration_git_target_key,project,goal_id,task_id,graph_id,prepare_node,branch_id,round,priority,ready_sequence,reserved
 FROM flow_integration_queue q WHERE integration_git_target_key=? AND NOT EXISTS(SELECT 1 FROM flow_integration_releases x WHERE x.reservation=q.identity) AND (reserved=1 OR EXISTS(
 SELECT 1 FROM flow_tasks t JOIN flow_nodes n ON n.project=t.project AND n.task_id=t.id
 AND n.graph_id=t.graph_id AND n.graph_revision=t.graph_revision
 WHERE t.project=q.project AND t.id=q.task_id AND t.goal_id=q.goal_id
 AND n.graph_id=q.graph_id AND n.id=q.prepare_node AND n.state='pending'))
 ORDER BY reserved DESC,priority DESC,ready_sequence,identity LIMIT 1`, t.Graph.Development.IntegrationGitTargetKey).Scan(&e.Identity, &e.IntegrationGitTargetKey, &e.Project, &e.Goal, &e.Task, &e.Graph, &e.Prepare, &e.BranchID, &e.Round, &e.Priority, &e.ReadySequence, &e.Reserved)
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
func integrationOwnsStage(e IntegrationEntry, p ProjectKey, t Task, n DevelopmentNodeBinding) bool {
	if e.Project != p || e.Task != t.ID || e.Graph != t.Graph.Revision.ID || e.BranchID != n.BranchID || e.Round != n.Round {
		return false
	}
	if n.Stage == DevelopmentPrepare {
		return e.Prepare == n.ID
	}
	return e.Reserved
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
