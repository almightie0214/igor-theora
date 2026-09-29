package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
)

// A verified continuation retires only obsolete investigation control. The
// source Node, accepted inputs, semantic round and workspace lineage stay intact.
func continueTaskCompletion(ctx context.Context, tx *sql.Tx, c TaskCompletionRecoveryCommand, q ExecutionRequest, b GoalBundle, g ExecutionGraph, resume ResumeReceipt) (TaskCompletionRecoveryReceipt, error) {
	var out TaskCompletionRecoveryReceipt
	if err := validateRestartNode(ctx, tx, q, g, q.Node, false); err != nil {
		return out, err
	}
	next, plan, err := taskCompletionContinuationGraph(ctx, tx, q, b, g, c.CommandID)
	if err != nil {
		return out, err
	}
	if err = persistDevelopmentRevision(ctx, tx, q, next, plan); err != nil {
		return out, err
	}
	recorded := c
	recorded.OwnerEvidence = nil
	out = TaskCompletionRecoveryReceipt{Command: recorded, Kind: "task_completion_continue", Reference: c.PathReference, Continued: true, SourceRun: c.SourceRun, Revision: lineageTask(next, c.Task).Graph.Revision, Node: c.SourceNode, Stage: c.Stage}
	// loadContinuation consumes this owner-issued resume without rewriting the
	// original result or inventing a checkpoint or budget approval.
	if _, err = tx.ExecContext(ctx, `INSERT INTO flow_events(project,entity_id,run_id,evidence) VALUES(?,?,?,?)`, c.Project, c.SourceNode, c.SourceRun, canonicalJSON(resume)); err != nil {
		return out, err
	}
	q.ExecutionGraph = out.Revision
	return out, resumeProjection(ctx, tx, q)
}

// A pending source is eligible only when its exact owner-issued resume is still
// blocked by an exhausted investigation. Ordinary pending work is not recovery.
func taskCompletionPendingResume(ctx context.Context, tx *sql.Tx, q ExecutionRequest, g ExecutionGraph) (ResumeReceipt, error) {
	resume, err := taskCompletionPendingResumeReceipt(ctx, tx, q)
	if err != nil {
		return resume, err
	}
	retired, err := taskCompletionRetiredInvestigations(ctx, tx, q, g)
	if err != nil {
		return resume, err
	}
	for _, edge := range g.Edges {
		if edge.To == q.Node && edge.Kind == RequiresSuccess && slices.Contains(retired, edge.From) {
			return resume, nil
		}
	}
	return resume, ErrResumeDenied
}

func taskCompletionPendingResumeReceipt(ctx context.Context, tx *sql.Tx, q ExecutionRequest) (ResumeReceipt, error) {
	var resume ResumeReceipt
	var raw []byte
	var current, runState string
	var state NodeState
	err := tx.QueryRowContext(ctx, `SELECT r.id,r.state,r.result,n.state FROM flow_nodes n
 JOIN flow_runs r ON r.project=n.project AND r.graph_id=n.graph_id AND r.node_id=n.id
 WHERE n.project=? AND n.graph_id=? AND n.graph_revision=? AND n.id=?
 ORDER BY r.graph_revision DESC,r.ordinal DESC LIMIT 1`, q.Project, q.ExecutionGraph.ID, q.ExecutionGraph.Revision, q.Node).Scan(&current, &runState, &raw, &state)
	if errors.Is(err, sql.ErrNoRows) {
		return resume, ErrResumeDenied
	}
	if err != nil {
		return resume, err
	}
	if state != NodePending || runState != "suspended" || current != q.RunID {
		return resume, ErrResumeDenied
	}
	var result SettleCommand
	if err = json.Unmarshal(raw, &result); err != nil {
		return resume, err
	}
	err = tx.QueryRowContext(ctx, `SELECT evidence FROM flow_events WHERE project=? AND run_id=? AND json_extract(evidence,'$.Resumed')=1 ORDER BY sequence DESC LIMIT 1`, q.Project, q.RunID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return resume, ErrResumeDenied
	}
	if err != nil {
		return resume, err
	}
	if err = json.Unmarshal(raw, &resume); err != nil {
		return resume, err
	}
	if !resume.Resumed || resume.RunID != q.RunID || result.Prerequisite != nil || !resumable(result, resume.BudgetReference) {
		return resume, ErrResumeDenied
	}
	return resume, nil
}

func taskCompletionContinuationGraph(ctx context.Context, tx *sql.Tx, q ExecutionRequest, b GoalBundle, g ExecutionGraph, identity string) (GoalBundle, DevelopmentExpansionPlan, error) {
	p := DevelopmentExpansionPlan{Identity: identity, Source: q.Node, ExpectedRevision: g.Revision, NextRevision: g.Revision.Revision + 1, TaskState: TaskActive, ReplaceReason: "task_completion_continue", CompletionNodes: g.CompletionNodes}
	retired, err := taskCompletionRetiredInvestigations(ctx, tx, q, g)
	if err != nil {
		return b, p, err
	}
	for _, id := range retired {
		if err := validateRestartNode(ctx, tx, q, g, id, false); err != nil {
			return b, p, err
		}
	}
	p.ReplaceNodes = retired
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
		if next.Tasks[i].ID != q.Task {
			continue
		}
		// Preserve causality without requiring a fabricated analysis success.
		// These exact owner-verified analyses are skipped in this projection.
		for j := range next.Tasks[i].Graph.Edges {
			edge := &next.Tasks[i].Graph.Edges[j]
			if slices.Contains(p.ReplaceNodes, edge.From) {
				edge.Kind = RequiresTerminal
			}
		}
	}
	next = canonicalBundle(next)
	return next, p, ValidateBundle(next.Project, next)
}
