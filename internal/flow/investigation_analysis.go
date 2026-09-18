package flow

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
)

// RequestInvestigation installs ordinary read-only Conductor work. Source
// success is deliberately not an incoming dependency of the analysis node.
func (r Root) RequestInvestigation(ctx context.Context, c InvestigationRequest) (out InvestigationReceipt, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	if err = validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return out, err
	}
	digest := commandDigest("investigation_request", c)
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		found, e := loadCommandReceipt(ctx, tx, c.Project, c.CommandID, digest, &out)
		if e != nil || found {
			return e
		}
		item, e := readInvestigation(ctx, tx, c.Project, c.Source)
		if e != nil {
			return e
		}
		if item.Decision != nil {
			return ErrInvestigation
		}
		var linked int
		if e = tx.QueryRowContext(ctx, `SELECT count(*) FROM flow_investigations WHERE project=? AND source=?`, c.Project, c.Source).Scan(&linked); e != nil {
			return e
		}
		if linked == 0 {
			if _, e = tx.ExecContext(ctx, `INSERT INTO flow_investigations(project,source,evidence) VALUES(?,?,?)`, c.Project, c.Source, canonicalJSON(item.Source)); e != nil {
				return e
			}
		}
		if item.Analysis != nil {
			out = *item.Analysis
		} else {
			if r.store.runtime.epoch == 0 {
				return ErrRuntimeUnavailable
			}
			out, e = registerInvestigation(ctx, tx, InvestigationMaterial{Source: item.Source, Generation: 1}, r.store.runtime.policy.Capacity)
			if e != nil {
				return e
			}
			if _, e = tx.ExecContext(ctx, `UPDATE flow_investigations SET analysis=? WHERE project=? AND source=?`, canonicalJSON(out), c.Project, c.Source); e != nil {
				return e
			}
		}
		return persistCommand(ctx, tx, c.Project, c.CommandID, c.Source, c.Source, digest, out)
	})
	return
}

func investigationPolicy(ctx context.Context, tx *sql.Tx, n InvestigationSource, b GoalBundle, g ExecutionGraph) error {
	if g.Development == nil || g.Development.ConflictAnalysis == nil || TaskIntentDigest(b, lineageTask(b, n.Task)) != n.Intent {
		return ErrInvestigation
	}
	allowed := g.Development.ConflictAnalysis.InvestigateStops
	if !allowed && g.Development.ConflictRepair != nil && g.Development.ConflictRepair.PrerequisiteRecovery {
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM flow_prerequisites WHERE project=? AND source=?`, n.Project, n.Run).Scan(&count); err != nil {
			return err
		}
		allowed = count == 1
	}
	if !allowed {
		return ErrInvestigation
	}
	scope, _, reason, err := scopeClaimAdmission(ctx, tx, n.Project)
	if err != nil {
		return err
	}
	if reason != "" || !slices.Contains(scope.Members, ScopeTaskRef{Goal: n.Goal, Task: n.Task}) {
		return ErrInvestigation
	}
	control, err := loadExecutionControl(ctx, tx, n.Project)
	if err != nil {
		return err
	}
	if control.Paused {
		return ErrInvestigation
	}
	return nil
}

func registerInvestigation(ctx context.Context, tx *sql.Tx, material InvestigationMaterial, capacity int) (out InvestigationReceipt, err error) {
	n := material.Source
	q := ExecutionRequest{Project: n.Project, Goal: n.Goal, Task: n.Task, Node: n.Node, RunID: n.Run}
	b, g, _, err := loadDevelopmentSnapshot(ctx, tx, q, capacity)
	if err != nil {
		return out, err
	}
	if err = investigationPolicy(ctx, tx, n, b, g); err != nil {
		return out, err
	}
	if err = investigationSourceCurrent(ctx, tx, n, g); err != nil {
		return out, err
	}
	id := NodeID(fmt.Sprintf("%s/investigation/%d", n.Run, material.Generation))
	p := g.Development.ConflictAnalysis
	var existing uint32
	for _, node := range g.Nodes {
		if node.Investigation != nil {
			existing++
		}
	}
	if existing >= p.MaxAnalyses {
		return out, ErrInvestigation
	}
	definition := Node{ID: id, Key: NodeKey(id), ExecutorKey: p.ExecutorKey, Policy: &p.Retry, Outcomes: []string{"analyzed"}, Outputs: []Port{{Name: "repair_proposal", Type: "repair_proposal"}}, Investigation: &material}
	next := buildInvestigationRevision(b, g, n, definition)
	if err = ValidateBundle(n.Project, next); err != nil {
		return out, err
	}
	plan := DevelopmentExpansionPlan{Identity: string(id), Source: n.Node, NextRevision: g.Revision.Revision + 1, ExpectedRevision: g.Revision, TaskState: TaskActive, AddNodes: []DevelopmentExpansionNode{{ID: id, State: NodePending}}}
	q.ExecutionGraph = g.Revision
	if err = persistDevelopmentRevision(ctx, tx, q, next, plan); err != nil {
		return out, err
	}
	if err = settleProjections(ctx, tx, q, capacity); err != nil {
		return out, err
	}
	return InvestigationReceipt{Source: n.Run, Node: id, Generation: material.Generation, Revision: lineageTask(next, n.Task).Graph.Revision}, nil
}

func investigationSourceCurrent(ctx context.Context, tx *sql.Tx, n InvestigationSource, g ExecutionGraph) error {
	var latest, state string
	var digest []byte
	if err := tx.QueryRowContext(ctx, `SELECT id,state,result_digest FROM flow_runs WHERE project=? AND graph_id=? AND node_id=? ORDER BY graph_revision DESC,ordinal DESC LIMIT 1`, n.Project, g.Revision.ID, n.Node).Scan(&latest, &state, &digest); err != nil {
		return err
	}
	if latest != n.Run || state != "suspended" || !equalDigest(digest, n.ResultDigest) {
		return ErrInvestigation
	}
	var current NodeState
	if err := tx.QueryRowContext(ctx, `SELECT state FROM flow_nodes WHERE project=? AND graph_id=? AND graph_revision=? AND id=?`, n.Project, g.Revision.ID, g.Revision.Revision, n.Node).Scan(&current); err != nil {
		return err
	}
	if current != NodeParked {
		return ErrInvestigation
	}
	return nil
}

func buildInvestigationRevision(b GoalBundle, g ExecutionGraph, n InvestigationSource, definition Node) GoalBundle {
	next := canonicalBundle(b)
	for i := range next.Tasks {
		if next.Tasks[i].ID != n.Task {
			continue
		}
		graph := &next.Tasks[i].Graph
		for _, node := range graph.Nodes {
			if node.ID == n.Node {
				definition.Inputs = slices.Clone(node.Inputs)
			}
		}
		graph.Nodes = append(graph.Nodes, definition)
		graph.Edges = append(graph.Edges, Edge{From: definition.ID, To: n.Node, Kind: RequiresSuccess})
		for _, edge := range g.Edges {
			if edge.To == n.Node && edge.Kind == Consumes {
				edge.To = definition.ID
				graph.Edges = append(graph.Edges, edge)
			}
		}
		graph.Revision.Revision++
	}
	next.Graph.Revision++
	return canonicalBundle(next)
}
