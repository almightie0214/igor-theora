package flow

import (
	"context"
	"database/sql"
	"encoding/hex"
	"slices"
)

func buildTaskCompletionRestart(ctx context.Context, tx *sql.Tx, q ExecutionRequest, b GoalBundle, g ExecutionGraph, snapshot DevelopmentExpansionSnapshot, digest [32]byte, noSend bool) (GoalBundle, DevelopmentExpansionPlan, error) {
	p := DevelopmentExpansionPlan{Identity: hex.EncodeToString(digest[:]), Source: q.Node, ExpectedRevision: g.Revision, NextRevision: g.Revision.Revision + 1, SnapshotDigest: developmentSnapshotDigest(snapshot), TaskState: TaskActive, ReplaceReason: "task_completion_restart"}
	closure, err := taskCompletionClosure(ctx, tx, q, g, noSend)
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
func taskCompletionClosure(ctx context.Context, tx *sql.Tx, q ExecutionRequest, g ExecutionGraph, noSend bool) ([]NodeID, error) {
	retired, err := taskCompletionRetiredInvestigations(ctx, tx, q, g)
	if err != nil {
		return nil, err
	}
	closure := append([]NodeID{q.Node}, retired...)
	for i := 0; i < len(closure); i++ {
		for _, edge := range g.Edges {
			if edge.From == closure[i] && !slices.Contains(closure, edge.To) {
				closure = append(closure, edge.To)
			}
		}
	}
	if err := validateRestartClosure(ctx, tx, q, g, closure, noSend); err != nil {
		return nil, err
	}
	slices.Sort(closure)
	return closure, nil
}

// Fresh and continuation paths share the exact same analysis retirement
// boundary. Accepted evidence never enters either replacement list.
func taskCompletionRetiredInvestigations(ctx context.Context, tx *sql.Tx, q ExecutionRequest, g ExecutionGraph) ([]NodeID, error) {
	var retired []NodeID
	for _, node := range g.Nodes {
		if node.Investigation != nil && node.Investigation.Source.Run == q.RunID {
			retire, err := restartInvestigationDisposition(ctx, tx, q, node)
			if err != nil {
				return nil, err
			}
			if retire {
				retired = append(retired, node.ID)
			}
		}
	}
	return retired, nil
}

func validateRestartClosure(ctx context.Context, tx *sql.Tx, q ExecutionRequest, g ExecutionGraph, closure []NodeID, noSend bool) error {
	source, _ := developmentBinding(g, q.Node)
	for _, id := range closure {
		if binding, ok := developmentBinding(g, id); ok {
			if binding.Retired || binding.BranchID != source.BranchID || binding.Round != source.Round {
				return ErrDevelopmentExpansion
			}
		} else if !restartAnalysisNode(g, id, q.RunID) {
			return ErrDevelopmentExpansion
		}
		if err := validateRestartNode(ctx, tx, q, g, id, noSend && id == q.Node); err != nil {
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

func restartInvestigationDisposition(ctx context.Context, tx *sql.Tx, q ExecutionRequest, node Node) (bool, error) {
	source := node.Investigation.Source
	if source.Project != q.Project || source.Goal != q.Goal || source.Task != q.Task || source.Node != q.Node {
		return false, ErrDevelopmentExpansion
	}
	item, err := readInvestigation(ctx, tx, q.Project, q.RunID)
	if err != nil {
		return false, err
	}
	if item.Analysis == nil || item.Source.ResultDigest != source.ResultDigest {
		return false, ErrDevelopmentExpansion
	}
	return restartInvestigationOutcome(ctx, tx, q, node, item)
}

func restartInvestigationOutcome(ctx context.Context, tx *sql.Tx, q ExecutionRequest, node Node, item InvestigationQuery) (bool, error) {
	// A genuinely accepted analysis is immutable evidence. If its proposed
	// repair was rejected and diagnostics are capped, preserve it and its
	// satisfied control edge instead of fabricating a different result.
	if item.AnalysisLimitReached && item.Decision != nil && item.Decision.Action == "revise_plan" && item.State == NodeSucceeded {
		var state NodeState
		var accepted sql.NullString
		if err := tx.QueryRowContext(ctx, `SELECT state,accepted_run_id FROM flow_nodes WHERE project=? AND graph_id=? AND graph_revision=? AND id=?`, q.Project, q.ExecutionGraph.ID, q.ExecutionGraph.Revision, node.ID).Scan(&state, &accepted); err != nil {
			return false, err
		}
		if state == NodeSucceeded && accepted.String != "" {
			return false, nil
		}
	}
	if item.Analysis.Node != node.ID || item.Decision != nil || (item.State != NodeFailed && item.State != NodeParked) {
		return false, ErrDevelopmentExpansion
	}
	return true, nil
}

func validateRestartNode(ctx context.Context, tx *sql.Tx, q ExecutionRequest, g ExecutionGraph, id NodeID, noSend bool) error {
	var state NodeState
	var accepted sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT state,accepted_run_id FROM flow_nodes WHERE project=? AND graph_id=? AND graph_revision=? AND id=?`, q.Project, g.Revision.ID, g.Revision.Revision, id).Scan(&state, &accepted); err != nil {
		return err
	}
	if accepted.String != "" || state == NodeRunning || state == NodeSucceeded {
		return ErrIntegrationReconciliationRequired
	}
	if id == q.Node && state != NodeParked && state != NodeFailed {
		if _, err := taskCompletionPendingResume(ctx, tx, q, g); err != nil {
			return err
		}
	}
	observation, err := observeDevelopmentNode(ctx, tx, q.Project, g, DevelopmentNodeBinding{ID: id}, NodeSnapshot{State: state})
	if err != nil {
		return err
	}
	if !restartEffectSettled(observation, q.RunID, noSend) {
		return ErrIntegrationReconciliationRequired
	}
	if id != q.Node && observation.RunID != "" && !restartAnalysisNode(g, id, q.RunID) {
		return ErrIntegrationReconciliationRequired
	}
	return validateRestartRunEffects(ctx, tx, q, g, id, noSend)
}

func restartEffectSettled(observation DevelopmentExpansionNode, run string, noSend bool) bool {
	return observation.EffectState == "settled" || noSend && observation.RunID == run
}

func validateRestartRunEffects(ctx context.Context, tx *sql.Tx, q ExecutionRequest, g ExecutionGraph, id NodeID, noSend bool) error {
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
		if err = ownerGateEffectsSettled(ctx, tx, ExecutionRequest{Project: q.Project, RunID: run}); err != nil && !(noSend && run == q.RunID) {
			return err
		}
		var retained int
		if err = tx.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM flow_claims WHERE project=? AND run_id=?)+(SELECT count(*) FROM flow_execution_resources WHERE project=? AND run_id=?)`, q.Project, run, q.Project, run).Scan(&retained); err != nil {
			return err
		}
		if retained != 0 {
			return ErrIntegrationReconciliationRequired
		}
	}
	return rows.Err()
}
