package flow

import (
	"context"
	"database/sql"
	"slices"
)

// A verified continuation retires only obsolete investigation control. The
// source Node, accepted inputs, semantic round and workspace lineage stay intact.
func continueTaskCompletion(ctx context.Context, tx *sql.Tx, c TaskCompletionRecoveryCommand, q ExecutionRequest, b GoalBundle, g ExecutionGraph, capacity int) (TaskCompletionRecoveryReceipt, error) {
	var out TaskCompletionRecoveryReceipt
	if err := validateRestartNode(ctx, tx, q, g, q.Node); err != nil {
		return out, err
	}
	next, plan, err := taskCompletionContinuationGraph(ctx, tx, q, b, g, c.CommandID)
	if err != nil {
		return out, err
	}
	if err = persistDevelopmentRevision(ctx, tx, q, next, plan); err != nil {
		return out, err
	}
	out = TaskCompletionRecoveryReceipt{Kind: "task_completion_continue", Reference: c.PathReference, Continued: true, SourceRun: c.SourceRun, Revision: lineageTask(next, c.Task).Graph.Revision, Implement: c.SourceNode}
	// loadContinuation consumes this owner-issued resume without rewriting the
	// original result or inventing a checkpoint or budget approval.
	resume := ResumeReceipt{Resumed: true, RunID: c.SourceRun}
	if _, err = tx.ExecContext(ctx, `INSERT INTO flow_events(project,entity_id,run_id,evidence) VALUES(?,?,?,?)`, c.Project, c.SourceNode, c.SourceRun, canonicalJSON(resume)); err != nil {
		return out, err
	}
	q.ExecutionGraph = out.Revision
	return out, resumeProjection(ctx, tx, q, capacity)
}

func taskCompletionContinuationGraph(ctx context.Context, tx *sql.Tx, q ExecutionRequest, b GoalBundle, g ExecutionGraph, identity string) (GoalBundle, DevelopmentExpansionPlan, error) {
	p := DevelopmentExpansionPlan{Identity: identity, Source: q.Node, ExpectedRevision: g.Revision, NextRevision: g.Revision.Revision + 1, TaskState: TaskActive, ReplaceReason: "task_completion_continue", CompletionNodes: g.CompletionNodes}
	for _, node := range g.Nodes {
		if node.Investigation == nil || node.Investigation.Source.Run != q.RunID {
			continue
		}
		if err := validateRestartInvestigation(ctx, tx, q, node); err != nil {
			return b, p, err
		}
		if err := validateRestartNode(ctx, tx, q, g, node.ID); err != nil {
			return b, p, err
		}
		p.ReplaceNodes = append(p.ReplaceNodes, node.ID)
	}
	for _, edge := range g.Edges {
		if slices.Contains(p.ReplaceNodes, edge.From) && (edge.To != q.Node || edge.Kind != RequiresSuccess) {
			return b, p, ErrDevelopmentExpansion
		}
	}
	next, err := buildDevelopmentRevision(b, g, q.Task, DevelopmentExpansionApplication{Plan: p}, nil)
	if err != nil {
		return b, p, err
	}
	for i := range next.Tasks {
		if next.Tasks[i].ID == q.Task {
			// Preserve causality without requiring a fabricated analysis success.
			// These exact owner-verified analyses are skipped in this projection.
			for j := range next.Tasks[i].Graph.Edges {
				edge := &next.Tasks[i].Graph.Edges[j]
				if slices.Contains(p.ReplaceNodes, edge.From) {
					edge.Kind = RequiresTerminal
				}
			}
		}
	}
	next = canonicalBundle(next)
	return next, p, ValidateBundle(next.Project, next)
}
