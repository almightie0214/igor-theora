package flow

import (
	"context"
	"database/sql"
	"encoding/hex"
	"slices"
)

func buildTaskCompletionRestart(ctx context.Context, tx *sql.Tx, q ExecutionRequest, b GoalBundle, g ExecutionGraph, snapshot DevelopmentExpansionSnapshot, digest [32]byte) (GoalBundle, DevelopmentExpansionPlan, error) {
	p := DevelopmentExpansionPlan{Identity: hex.EncodeToString(digest[:]), Source: q.Node, ExpectedRevision: g.Revision, NextRevision: g.Revision.Revision + 1, SnapshotDigest: developmentSnapshotDigest(snapshot), TaskState: TaskActive, ReplaceReason: "task_completion_restart"}
	closure, err := taskCompletionClosure(ctx, tx, q, g)
	if err != nil {
		return b, p, err
	}
	p.ReplaceNodes = closure
	source, _ := developmentBinding(g, q.Node)
	p.AddNodes, p.AddEdges, err = developmentAttemptNodes(p.Identity, source.Round, source.BranchID, DevelopmentImplement)
	if err != nil {
		return b, p, err
	}
	var prepare NodeID
	for _, id := range closure {
		if binding, ok := developmentBinding(g, id); ok && binding.Stage == DevelopmentPrepare {
			if prepare != "" {
				return b, p, ErrDevelopmentExpansion
			}
			prepare = id
		}
	}
	if prepare == "" {
		return b, p, ErrDevelopmentExpansion
	}
	for _, edge := range g.Edges {
		if slices.Contains(closure, edge.To) && !slices.Contains(closure, edge.From) && edge.Kind != Consumes {
			edge.To = p.AddNodes[0].ID
			if !slices.Contains(p.AddEdges, edge) {
				p.AddEdges = append(p.AddEdges, edge)
			}
		}
	}
	p.CompletionNodes = developmentCompletion(snapshot.CompletionNodes, closure, p.AddNodes[len(p.AddNodes)-1].ID)
	bindings, err := developmentAttemptBindings(g, p, prepare)
	if err != nil {
		return b, p, err
	}
	next, err := buildDevelopmentRevision(b, g, q.Task, DevelopmentExpansionApplication{Plan: p, Bindings: bindings}, nil)
	return next, p, err
}

// Only source-owned development descendants and exact exhausted investigations
// may retire. Accepted consumers and active work remain protected.
func taskCompletionClosure(ctx context.Context, tx *sql.Tx, q ExecutionRequest, g ExecutionGraph) ([]NodeID, error) {
	closure := []NodeID{q.Node}
	for _, node := range g.Nodes {
		if node.Investigation != nil && node.Investigation.Source.Run == q.RunID {
			if err := validateRestartInvestigation(ctx, tx, q, node); err != nil {
				return nil, err
			}
			closure = append(closure, node.ID)
		}
	}
	for i := 0; i < len(closure); i++ {
		for _, edge := range g.Edges {
			if edge.From == closure[i] && !slices.Contains(closure, edge.To) {
				closure = append(closure, edge.To)
			}
		}
	}
	if err := validateRestartClosure(ctx, tx, q, g, closure); err != nil {
		return nil, err
	}
	slices.Sort(closure)
	return closure, nil
}

func validateRestartClosure(ctx context.Context, tx *sql.Tx, q ExecutionRequest, g ExecutionGraph, closure []NodeID) error {
	source, _ := developmentBinding(g, q.Node)
	for _, id := range closure {
		if binding, ok := developmentBinding(g, id); ok {
			if binding.Retired || binding.BranchID != source.BranchID || binding.Round != source.Round {
				return ErrDevelopmentExpansion
			}
		} else if !restartAnalysisNode(g, id, q.RunID) {
			return ErrDevelopmentExpansion
		}
		if err := validateRestartNode(ctx, tx, q, g, id); err != nil {
			return err
		}
	}
	return nil
}

func restartAnalysisNode(g ExecutionGraph, id NodeID, run string) bool {
	for _, node := range g.Nodes {
		if node.ID == id {
			return node.Investigation != nil && node.Investigation.Source.Run == run
		}
	}
	return false
}

func validateRestartInvestigation(ctx context.Context, tx *sql.Tx, q ExecutionRequest, node Node) error {
	source := node.Investigation.Source
	if source.Project != q.Project || source.Goal != q.Goal || source.Task != q.Task || source.Node != q.Node {
		return ErrDevelopmentExpansion
	}
	item, err := readInvestigation(ctx, tx, q.Project, q.RunID)
	if err != nil {
		return err
	}
	if item.Analysis == nil || item.Analysis.Node != node.ID || item.Decision != nil || (item.State != NodeFailed && item.State != NodeParked) || item.Source.ResultDigest != source.ResultDigest {
		return ErrDevelopmentExpansion
	}
	return nil
}

func validateRestartNode(ctx context.Context, tx *sql.Tx, q ExecutionRequest, g ExecutionGraph, id NodeID) error {
	var state NodeState
	var accepted sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT state,accepted_run_id FROM flow_nodes WHERE project=? AND graph_id=? AND graph_revision=? AND id=?`, q.Project, g.Revision.ID, g.Revision.Revision, id).Scan(&state, &accepted); err != nil {
		return err
	}
	if accepted.String != "" || state == NodeRunning || state == NodeSucceeded {
		return ErrIntegrationReconciliationRequired
	}
	if id == q.Node && state != NodeParked && state != NodeFailed {
		return ErrResumeDenied
	}
	observation, err := observeDevelopmentNode(ctx, tx, q.Project, g, DevelopmentNodeBinding{ID: id}, NodeSnapshot{State: state})
	if err != nil {
		return err
	}
	if observation.EffectState != "settled" {
		return ErrIntegrationReconciliationRequired
	}
	if id != q.Node && observation.RunID != "" && !restartAnalysisNode(g, id, q.RunID) {
		return ErrIntegrationReconciliationRequired
	}
	return validateRestartRunEffects(ctx, tx, q, g, id)
}

func validateRestartRunEffects(ctx context.Context, tx *sql.Tx, q ExecutionRequest, g ExecutionGraph, id NodeID) error {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM flow_runs WHERE project=? AND graph_id=? AND node_id=?`, q.Project, g.Revision.ID, id)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var run string
		if err = rows.Scan(&run); err != nil {
			return err
		}
		if err = ownerGateEffectsSettled(ctx, tx, ExecutionRequest{Project: q.Project, RunID: run}); err != nil {
			return err
		}
		var retained int
		if err = tx.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM flow_slots WHERE project=? AND run_id=?)+(SELECT count(*) FROM flow_execution_resources WHERE project=? AND run_id=?)`, q.Project, run, q.Project, run).Scan(&retained); err != nil {
			return err
		}
		if retained != 0 {
			return ErrIntegrationReconciliationRequired
		}
	}
	return rows.Err()
}
