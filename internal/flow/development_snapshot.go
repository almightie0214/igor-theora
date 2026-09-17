package flow

import (
	"context"
	"database/sql"
	"encoding/json"
)

func validateDevelopmentInitial(b GoalBundle) error {
	for _, task := range b.Tasks {
		for _, node := range task.Graph.Nodes {
			if node.Investigation != nil || node.InvestigationContinuation != nil || node.ConflictAnalysis != nil || node.ConflictRepair != nil || node.ReviewTriage != nil || node.PrerequisiteAnalysis != nil || node.PrerequisiteWork != nil || node.PrerequisiteContinuation != nil {
				return ErrConflictAnalysis
			}
		}
		if task.Graph.Development == nil {
			continue
		}
		for _, n := range task.Graph.Development.Nodes {
			if n.Retired || n.Round != 1 {
				return ErrDevelopmentExpansion
			}
		}
	}
	return nil
}

// PlanDevelopment is a read-only diagnostic and adversarial-test seam. Normal
// execution uses SettleDevelopmentResult so replay detection and fresh planning
// share the kernel transaction.
func (r Root) PlanDevelopment(ctx context.Context, c SettleCommand) (DevelopmentExpansionPlan, error) {
	var plan DevelopmentExpansionPlan
	if r.store == nil {
		return plan, ErrRuntimeUnavailable
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	err := r.store.write(ctx, func(tx *sql.Tx) error {
		q, _, err := r.store.settlementRun(ctx, tx, c)
		if err != nil {
			return err
		}
		_, _, snapshot, err := loadDevelopmentSnapshot(ctx, tx, q, r.store.runtime.policy.Capacity)
		if err != nil {
			return err
		}
		plan, err = PlanDevelopmentExpansion(DevelopmentExpansionRequest{Graph: snapshot, Source: q.Node, Result: c})
		return err
	})
	return plan, err
}

func loadDevelopmentSnapshot(ctx context.Context, tx *sql.Tx, q ExecutionRequest, capacity int) (GoalBundle, ExecutionGraph, DevelopmentExpansionSnapshot, error) {
	s, _, err := loadClaimSnapshot(ctx, tx, ClaimCommand{Project: q.Project, Goal: q.Goal}, capacity)
	var graph ExecutionGraph
	var snapshot DevelopmentExpansionSnapshot
	if err != nil {
		return s.Bundle, graph, snapshot, err
	}
	for _, task := range s.Bundle.Tasks {
		if task.ID == q.Task {
			graph = task.Graph
		}
	}
	if graph.Development == nil {
		return s.Bundle, graph, snapshot, ErrDevelopmentExpansion
	}
	snapshot.Revision, snapshot.Template = graph.Revision, graph.Development.Policy
	snapshot.ReviewTriage = graph.Development.ReviewTriage
	snapshot.CompletionNodes = graph.CompletionNodes
	for _, binding := range graph.Development.Nodes {
		n, err := observeDevelopmentNode(ctx, tx, q.Project, graph, binding, s.Nodes[binding.ID])
		if err != nil {
			return s.Bundle, graph, snapshot, err
		}
		snapshot.Nodes = append(snapshot.Nodes, n)
	}
	snapshot.Edges = developmentControlEdges(graph)
	return s.Bundle, graph, snapshot, nil
}

func observeDevelopmentNode(ctx context.Context, tx *sql.Tx, project ProjectKey, g ExecutionGraph, b DevelopmentNodeBinding, state NodeSnapshot) (DevelopmentExpansionNode, error) {
	n := DevelopmentExpansionNode{ID: b.ID, Stage: b.Stage, Round: b.Round, BranchID: b.BranchID, State: state.State, EffectState: "settled"}
	// Runs remain attached to their original immutable revision. Inspect all history
	// rather than inferring safety from the current projection having no active run.
	rows, err := tx.QueryContext(ctx, `SELECT id,state,result_digest,result,EXISTS(SELECT 1 FROM flow_gate_confirmations c WHERE c.project=r.project AND c.run_id=r.id AND c.result_digest=r.result_digest) FROM flow_runs r WHERE project=? AND graph_id=? AND node_id=? ORDER BY graph_revision,ordinal`, project, g.Revision.ID, b.ID)
	if err != nil {
		return n, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, runState string
		var digest, data []byte
		var confirmed bool
		if err := rows.Scan(&id, &runState, &digest, &data, &confirmed); err != nil {
			return n, err
		}
		workspaceConfirmed, err := workspaceRecoveryConfirmed(ctx, tx, project, id, digest)
		if err != nil {
			return n, err
		}
		confirmed = confirmed || workspaceConfirmed
		n.RunID = id
		if len(digest) == 32 {
			copy(n.ResultDigest[:], digest)
		}
		if runState == "running" {
			n.EffectState = "unknown"
			continue
		}
		var result SettleCommand
		if len(data) == 0 {
			n.EffectState = "unknown"
			continue
		}
		if err := json.Unmarshal(data, &result); err != nil {
			return n, err
		}
		if result.EffectState != "settled" && !confirmed {
			n.EffectState = "unknown"
		}
	}
	return n, rows.Err()
}
