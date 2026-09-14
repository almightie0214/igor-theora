package flow

import (
	"context"
	"database/sql"
	"reflect"
)

func validateConflictAnalysisAdmission(ctx context.Context, tx *sql.Tx, c RequestConflictAnalysisCommand, n IntegrationConflictNotification, g ExecutionGraph, s DevelopmentExpansionSnapshot) error {
	if n.Project != c.Project || n.Goal != c.Goal || n.Task != c.Task || n.Identity != c.Notification {
		return ErrConflictAnalysis
	}
	if n.Revision != c.SourceRevision || g.Revision != c.ExpectedRevision {
		return ErrRevisionConflict
	}
	p := g.Development.ConflictAnalysis
	if p == nil || p.BudgetReference != c.BudgetReference || n.EffectState != "settled" || g.Development.IntegrationGitTargetKey != n.IntegrationGitTargetKey {
		return ErrConflictAnalysis
	}
	if err := validateAnalysisSource(n, g, s); err != nil {
		return err
	}
	var count int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM flow_conflict_analyses WHERE project=? AND task_id=?", c.Project, c.Task).Scan(&count); err != nil {
		return err
	}
	if uint64(count) >= uint64(p.MaxAnalyses) {
		return ErrConflictAnalysis
	}
	return validateAnalysisEffects(ctx, tx, n, g)
}

func validateAnalysisSource(n IntegrationConflictNotification, g ExecutionGraph, s DevelopmentExpansionSnapshot) error {
	binding, ok := developmentBinding(g, n.Node)
	if !ok || binding.Retired || binding.Stage != DevelopmentPrepare {
		return ErrConflictAnalysis
	}
	sourceFound := false
	for _, node := range s.Nodes {
		if node.BranchID != binding.BranchID {
			continue
		}
		if node.EffectState != "settled" || node.State == NodeRunning {
			return ErrConflictAnalysis
		}
		if node.ID == n.Node {
			sourceFound = node.RunID == n.RunID && node.State == NodeParked
		}
	}
	if !sourceFound {
		return ErrConflictAnalysis
	}
	return nil
}

func validateAnalysisEffects(ctx context.Context, tx *sql.Tx, n IntegrationConflictNotification, g ExecutionGraph) error {
	var count int
	// An acknowledgment never settles effect ownership. Inspect the durable target
	// intent and quarantine as well as the source's normalized observation.
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM flow_integration_intents i JOIN flow_integration_queue q ON q.identity=i.reservation LEFT JOIN flow_integration_settlements s ON s.intent=i.identity WHERE q.identity=? AND s.intent IS NULL`, n.Reservation).Scan(&count); err != nil {
		return err
	}
	if count != 0 {
		return ErrConflictAnalysis
	}
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM flow_slots s JOIN flow_runs r ON r.project=s.project AND r.id=s.run_id WHERE r.project=? AND r.graph_id=?`, n.Project, g.Revision.ID).Scan(&count); err != nil {
		return err
	}
	if count != 0 {
		return ErrConflictAnalysis
	}
	var reserved bool
	if err := tx.QueryRowContext(ctx, `SELECT (reserved OR EXISTS(SELECT 1 FROM flow_integration_releases x WHERE x.reservation=flow_integration_queue.identity)) FROM flow_integration_queue WHERE identity=? AND project=? AND task_id=? AND integration_git_target_key=? AND prepare_node=?`, n.Reservation, n.Project, n.Task, n.IntegrationGitTargetKey, n.Node).Scan(&reserved); err != nil {
		return err
	}
	if !reserved {
		return ErrConflictAnalysis
	}
	return nil
}

func analysisNode(id NodeID, p ConflictAnalysisPolicy, m ConflictAnalysisMaterial) Node {
	retry := p.Retry
	return Node{ID: id, Key: NodeKey(id), ExecutorKey: p.ExecutorKey, Policy: &retry, Outcomes: []string{"analyzed"}, Outputs: []Port{{Name: "repair_proposal", Type: "repair_proposal", Version: 1}}, ConflictAnalysis: &m}
}

func buildConflictAnalysisRevision(b GoalBundle, c RequestConflictAnalysisCommand, n IntegrationConflictNotification, id NodeID) (GoalBundle, error) {
	b = canonicalBundle(b)
	for i := range b.Tasks {
		if b.Tasks[i].ID != c.Task {
			continue
		}
		g := &b.Tasks[i].Graph
		m := ConflictAnalysisMaterial{Source: n, Incident: c.Incident, BudgetReference: c.BudgetReference, ExpectedRevision: c.ExpectedRevision}
		g.Nodes = append(g.Nodes, analysisNode(id, *g.Development.ConflictAnalysis, m))
		// The analysis is not a completion alternative. All existing Publish leaves
		// wait for it, and remain parked until a later effect-aware repair command.
		for _, leaf := range g.CompletionNodes {
			g.Edges = append(g.Edges, Edge{From: id, To: leaf, Kind: RequiresSuccess})
		}
		g.Revision.Revision++
	}
	b.Graph.Revision++
	b = canonicalBundle(b)
	if err := ValidateBundle(b.Project, b); err != nil {
		return b, err
	}
	return b, nil
}

func validateConflictAnalysisGraph(g ExecutionGraph) error {
	if err := validateConflictRepairGraph(g); err != nil {
		return err
	}
	var p *ConflictAnalysisPolicy
	if g.Development != nil {
		p = g.Development.ConflictAnalysis
	}
	if p != nil {
		if !validIntegrationKey(p.ExecutorKey) || !validIntegrationKey(p.BudgetReference) || p.MaxAnalyses == 0 {
			return ErrConflictAnalysis
		}
		if err := validatePolicy(&p.Retry, "conflict_analysis.retry"); err != nil {
			return err
		}
	}
	for _, node := range g.Nodes {
		if node.ConflictAnalysis == nil {
			continue
		}
		if p == nil {
			return ErrConflictAnalysis
		}
		want := analysisNode(node.ID, *p, *node.ConflictAnalysis)
		want.Inputs = sortValues(want.Inputs)
		if !reflect.DeepEqual(want, node) {
			return ErrConflictAnalysis
		}
	}
	return nil
}
