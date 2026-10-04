package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
)

// A verified continuation retires only obsolete investigation control. The
// source WorkUnit, accepted inputs, semantic round and workspace lineage stay intact.
func continueTaskCompletion(ctx context.Context, tx *sql.Tx, c TaskCompletionRecoveryCommand, q ExecutionRequest, b GoalBundle, g WorkflowSpecification, resume ResumeReceipt, unsealed bool) (TaskCompletionRecoveryReceipt, error) {
	var out TaskCompletionRecoveryReceipt
	if err := validateTaskContinuationNode(ctx, tx, c, q, g, resume, unsealed); err != nil {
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
	out = TaskCompletionRecoveryReceipt{Command: recorded, Kind: "task_completion_continue", Reference: c.PathReference, Continued: true, SourceRun: c.SourceRun, WorkflowRun: lineageTask(next, c.Task).Workflow.WorkflowRun, WorkUnit: c.SourceWork, Stage: c.Stage, SubmissionNotStarted: unsealed}
	// loadContinuation consumes this owner-issued resume without rewriting the
	// original result or inventing a checkpoint or budget approval.
	if _, err = tx.ExecContext(ctx, `INSERT INTO flow_events(project,entity_id,run_id,evidence) VALUES(?,?,?,?)`, c.Project, c.SourceWork, c.SourceRun, canonicalJSON(resume)); err != nil {
		return out, err
	}
	q.WorkflowRun = out.WorkflowRun
	return out, resumeProjection(ctx, tx, q)
}

// A pending source is eligible only when its exact owner-issued resume is still
// blocked by an exhausted investigation. Ordinary pending work is not recovery.
func taskCompletionPendingResume(ctx context.Context, tx *sql.Tx, q ExecutionRequest, g WorkflowSpecification) (ResumeReceipt, error) {
	resume, err := taskCompletionPendingResumeReceipt(ctx, tx, q)
	if err != nil {
		return resume, err
	}
	retired, err := taskCompletionRetiredInvestigations(ctx, tx, q, g)
	if err != nil {
		return resume, err
	}
	if len(retired) != 0 {
		return resume, nil
	}
	return resume, ErrResumeDenied
}

func taskCompletionPendingResumeReceipt(ctx context.Context, tx *sql.Tx, q ExecutionRequest) (ResumeReceipt, error) {
	var resume ResumeReceipt
	var raw []byte
	var current, runState string
	var state WorkState
	err := tx.QueryRowContext(ctx, `SELECT r.id,r.state,r.result,n.state FROM flow_work_records n
 JOIN flow_execution_records r ON r.project=n.project AND r.id=n.current_execution
 WHERE n.project=? AND n.workflow_id=? AND n.id=?
 AND NOT EXISTS(SELECT 1 FROM flow_claims c WHERE c.project=r.project AND c.run_id=r.id)`, q.Project, q.WorkflowRun, q.WorkUnit).Scan(&current, &runState, &raw, &state)
	if errors.Is(err, sql.ErrNoRows) {
		return resume, ErrResumeDenied
	}
	if err != nil {
		return resume, err
	}
	if state != WorkPending || runState != "suspended" || current != q.RunID {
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

func taskCompletionContinuationGraph(ctx context.Context, tx *sql.Tx, q ExecutionRequest, b GoalBundle, g WorkflowSpecification, identity string) (GoalBundle, DevelopmentExpansionPlan, error) {
	p := DevelopmentExpansionPlan{Identity: identity, Source: q.WorkUnit, WorkflowRun: g.WorkflowRun, TaskState: TaskActive, ReplaceReason: "task_completion_continue", Required: g.Required}
	retired, err := taskCompletionRetiredInvestigations(ctx, tx, q, g)
	if err != nil {
		return b, p, err
	}
	for _, id := range retired {
		if err := validateRestartNode(ctx, tx, q, g, id, false); err != nil {
			return b, p, err
		}
	}
	p.ReplaceUnits = retired
	for _, edge := range g.Requirements {
		if slices.Contains(p.ReplaceUnits, edge.From) && (edge.To != q.WorkUnit || edge.Kind != RequiresSuccess) {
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
		for j := range next.Tasks[i].Workflow.Requirements {
			edge := &next.Tasks[i].Workflow.Requirements[j]
			if slices.Contains(p.ReplaceUnits, edge.From) {
				edge.Kind = RequiresTerminal
			}
		}
	}
	next = canonicalBundle(next)
	return next, p, ValidateBundle(next.Project, next)
}

func validateTaskContinuationNode(ctx context.Context, tx *sql.Tx, c TaskCompletionRecoveryCommand, q ExecutionRequest, g WorkflowSpecification, resume ResumeReceipt, unsealed bool) error {
	if resume.StoppedProcess != nil {
		if err := validateStoppedProcessEvidence(ctx, tx, c.Project, *resume.StoppedProcess, c.SourceRun, c.ResultDigest); err != nil {
			return err
		}
		// The shared validator waives only this exact source's effect assertion;
		// all prior executions and retained claims still undergo normal validation.
		return validateRestartNode(ctx, tx, q, g, q.WorkUnit, true)
	}
	return validateRestartNode(ctx, tx, q, g, q.WorkUnit, unsealed)
}
