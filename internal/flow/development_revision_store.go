package flow

import (
	"context"
	"database/sql"
	"math"
)

// Copy current projections after source settlement; immutable definitions and
// original Run revision/input/policy/result rows stay untouched.
func persistDevelopmentRevision(ctx context.Context, tx *sql.Tx, q ExecutionRequest, b GoalBundle, p DevelopmentExpansionPlan) error {
	if b.Graph.Revision > math.MaxInt64 || p.NextRevision > math.MaxInt64 {
		return ErrRevisionConflict
	}
	var g ExecutionGraph
	for _, task := range b.Tasks {
		if task.ID == q.Task {
			g = task.Graph
		}
	}
	if err := insertGraph(ctx, tx, b.Project, g.Revision, "execution", b.ID, q.Task, canonicalJSON(g)); err != nil {
		return err
	}
	if err := insertGraph(ctx, tx, b.Project, b.Graph, "task", b.ID, nil, canonicalJSON(b)); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO flow_nodes(project,graph_id,graph_revision,id,node_key,task_id,state,accepted_run_id,reason,retry_count,retry_delay_ns)
 SELECT project,graph_id,?,id,node_key,task_id,state,accepted_run_id,reason,retry_count,retry_delay_ns FROM flow_nodes WHERE project=? AND graph_id=? AND graph_revision=?`, g.Revision.Revision, q.Project, q.ExecutionGraph.ID, q.ExecutionGraph.Revision)
	if err != nil {
		return err
	}
	for _, node := range p.AddNodes {
		_, err = tx.ExecContext(ctx, `INSERT INTO flow_nodes(project,graph_id,graph_revision,id,node_key,task_id,state,reason) VALUES(?,?,?,?,?,?,?,?)`, q.Project, g.Revision.ID, g.Revision.Revision, node.ID, node.ID, q.Task, node.State, canonicalJSON([]DecisionReason{{Code: "development_expansion"}}))
		if err != nil {
			return err
		}
	}
	if p.Triage != "" {
		if err := persistReviewTriage(ctx, tx, q, g, p); err != nil {
			return err
		}
	}
	if err := retireDevelopmentNodes(ctx, tx, q.Project, g, p); err != nil {
		return err
	}
	if err := developmentRevisionCAS(ctx, tx, q, b, g); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO flow_events(project,entity_id,run_id,evidence) VALUES(?,?,?,?)`, q.Project, p.Identity, q.RunID, canonicalJSON(p))
	return err
}

func retireDevelopmentNodes(ctx context.Context, tx *sql.Tx, project ProjectKey, g ExecutionGraph, p DevelopmentExpansionPlan) error {
	for _, id := range p.ReplaceNodes {
		if _, err := tx.ExecContext(ctx, `UPDATE flow_nodes SET state='skipped',reason=? WHERE project=? AND graph_id=? AND graph_revision=? AND id=?`, canonicalJSON([]DecisionReason{{Code: p.ReplaceReason, SourceNode: p.Source}}), project, g.Revision.ID, g.Revision.Revision, id); err != nil {
			return err
		}
	}
	// Publish waits for trusted readiness. Preserve a sibling's sealed readiness;
	// ordinary expansion cannot revoke it or reopen retired/unknown-effect leaves.
	// A parked business outcome also parks pending nodes in its source branch.
	if g.Development == nil {
		return nil
	}
	source, _ := developmentBinding(g, p.Source)
	for _, binding := range g.Development.Nodes {
		if binding.Stage != DevelopmentPublish && (p.TaskState != TaskParked || binding.BranchID != source.BranchID) {
			continue
		}
		preserve, err := preserveIntegrationReadiness(ctx, tx, project, g, binding)
		if err != nil {
			return err
		}
		if preserve {
			continue
		}
		if _, err := tx.ExecContext(ctx, `UPDATE flow_nodes SET state='parked',reason=? WHERE project=? AND graph_id=? AND graph_revision=? AND id=? AND state IN ('pending','parked')`, canonicalJSON([]DecisionReason{{Code: p.ParkReason, SourceNode: p.Source}}), project, g.Revision.ID, g.Revision.Revision, binding.ID); err != nil {
			return err
		}
	}
	return nil
}

func developmentRevisionCAS(ctx context.Context, tx *sql.Tx, q ExecutionRequest, b GoalBundle, g ExecutionGraph) error {
	result, err := tx.ExecContext(ctx, `UPDATE flow_tasks SET graph_revision=? WHERE project=? AND id=? AND graph_id=? AND graph_revision=?`, g.Revision.Revision, q.Project, q.Task, g.Revision.ID, q.ExecutionGraph.Revision)
	if err != nil {
		return err
	}
	if count, err := result.RowsAffected(); err != nil || count != 1 {
		return ErrRevisionConflict
	}
	result, err = tx.ExecContext(ctx, `UPDATE flow_goals SET graph_revision=? WHERE project=? AND id=? AND graph_id=? AND graph_revision=?`, b.Graph.Revision, q.Project, q.Goal, b.Graph.ID, b.Graph.Revision-1)
	if err != nil {
		return err
	}
	if count, err := result.RowsAffected(); err != nil || count != 1 {
		return ErrRevisionConflict
	}
	return nil
}
