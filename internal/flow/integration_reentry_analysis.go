package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
)

// Only accepted conflict-reprepare authority can carry an external analysis
// prerequisite into a budget reentry. The immutable repair receipt authenticates
// its original Prepare; the current graph retains that edge across later reentries.
func integrationReentryPrerequisites(ctx context.Context, tx *sql.Tx, q ExecutionRequest, g ExecutionGraph) ([]Edge, error) {
	source, _ := developmentBinding(g, q.Node)
	var out []Edge
	for _, edge := range g.Edges {
		to, managed := developmentBinding(g, edge.To)
		if !managed || to.Retired || to.BranchID != source.BranchID || to.Round != source.Round || edge.Kind == Consumes {
			continue
		}
		if _, local := developmentBinding(g, edge.From); local {
			continue
		}
		if edge.Kind != RequiresSuccess || to.Stage != DevelopmentPrepare {
			return nil, ErrDevelopmentExpansion
		}
		if err := authenticateReentryAnalysis(ctx, tx, q, g, edge, to); err != nil {
			return nil, err
		}
		out = append(out, edge)
	}
	return out, nil
}

func authenticateReentryAnalysis(ctx context.Context, tx *sql.Tx, q ExecutionRequest, g ExecutionGraph, edge Edge, to DevelopmentNodeBinding) error {
	var material *ConflictAnalysisMaterial
	for _, n := range g.Nodes {
		if n.ID == edge.From {
			material = n.ConflictAnalysis
		}
	}
	if material == nil || material.Source.Project != q.Project || material.Source.Goal != q.Goal || material.Source.Task != q.Task {
		return ErrDevelopmentExpansion
	}
	var raw []byte
	if err := tx.QueryRowContext(ctx, "SELECT evidence FROM flow_conflict_repairs WHERE project=? AND task_id=? AND identity=?", q.Project, q.Task, material.Source.Identity).Scan(&raw); err != nil {
		return err
	}
	var repair ConflictRepairReceipt
	if err := json.Unmarshal(raw, &repair); err != nil {
		return err
	}
	if err := validateReentryRepairLineage(g, repair, material.Source.Identity, edge.From, to); err != nil {
		return err
	}
	return validateReentryAnalysisResult(ctx, tx, q, g, edge.From, material.Source.Identity)
}

func validateReentryRepairLineage(g ExecutionGraph, repair ConflictRepairReceipt, notification string, analysis NodeID, to DevelopmentNodeBinding) error {
	if repair.Action != ConflictReprepare || len(repair.Nodes) != 4 || repair.Notification != notification {
		return ErrDevelopmentExpansion
	}
	original, ok := developmentBinding(g, repair.Nodes[0])
	if !ok || original.Stage != DevelopmentPrepare || original.BranchID != to.BranchID || original.Round > to.Round {
		return ErrDevelopmentExpansion
	}
	if !slices.Contains(g.Edges, Edge{From: analysis, To: original.ID, Kind: RequiresSuccess}) {
		return ErrDevelopmentExpansion
	}
	return nil
}

func validateReentryAnalysisResult(ctx context.Context, tx *sql.Tx, q ExecutionRequest, g ExecutionGraph, analysis NodeID, notification string) error {
	var raw []byte
	if err := tx.QueryRowContext(ctx, "SELECT evidence FROM flow_conflict_analyses WHERE project=? AND task_id=? AND identity=?", q.Project, q.Task, notification).Scan(&raw); err != nil {
		return err
	}
	var receipt ConflictAnalysisReceipt
	if err := json.Unmarshal(raw, &receipt); err != nil {
		return err
	}
	if receipt.Node != analysis || receipt.Notification != notification {
		return ErrDevelopmentExpansion
	}
	var state string
	err := tx.QueryRowContext(ctx, `SELECT n.state,r.result FROM flow_nodes n JOIN flow_runs r ON r.project=n.project AND r.id=n.accepted_run_id WHERE n.project=? AND n.graph_id=? AND n.graph_revision=? AND n.id=?`, q.Project, g.Revision.ID, g.Revision.Revision, analysis).Scan(&state, &raw)
	if err != nil {
		return err
	}
	var result SettleCommand
	if err := json.Unmarshal(raw, &result); err != nil {
		return err
	}
	if state != string(NodeSucceeded) || result.Class != "success" || result.EffectState != "settled" {
		return ErrDevelopmentExpansion
	}
	return nil
}
