package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

const currentContinuationQuery = `SELECT r.id,r.result FROM flow_work_progress p JOIN flow_execution_records r ON r.project=p.project AND r.id=p.current_execution WHERE p.project=? AND p.workflow_id=? AND p.id=?`

// The current progress pointer selects the immutable continuation claim; a new
// work item without a current execution uses its registered source lineage.
func loadContinuation(ctx context.Context, tx *sql.Tx, q *ExecutionRequest) error {
	if err := loadTaskCompletionRestartLineage(ctx, tx, q); err != nil {
		return err
	}
	var data []byte
	var run string
	err := tx.QueryRowContext(ctx, currentContinuationQuery, q.Project, q.WorkflowRun, q.WorkUnit).Scan(&run, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return loadRegisteredWorkContinuation(ctx, tx, q)
	}
	if err != nil {
		return err
	}
	var result settledRunResult
	if len(data) != 0 {
		if err = json.Unmarshal(data, &result); err != nil {
			return err
		}
	}
	return loadSettledContinuation(ctx, tx, q, run, result)
}

// Select continuation from the retained result after locating its current Run.
func loadSettledContinuation(ctx context.Context, tx *sql.Tx, q *ExecutionRequest, run string, result settledRunResult) error {
	if loaded, err := loadStoppedProcessContinuation(ctx, tx, q, run, result.SettleCommand); err != nil || loaded {
		return err
	}
	if result.Class != "parked" && result.Class != "budget_exhausted" {
		if loaded, err := loadUnsealedSubmissionContinuation(ctx, tx, q, run, result.SettleCommand); err != nil || loaded {
			return err
		}
		return inheritClaimContinuation(ctx, tx, q, run)
	}
	if result.Reason == "crew_configuration_required" {
		// The source stopped before Studio admission. Preserve its Flow history,
		// but start a new model Run after current Crew preparation succeeds.
		return nil
	}
	q.ContinuationRun = run
	q.Checkpoint = result.Checkpoint
	q.RemainingWork = result.RemainingWork
	if result.TokenAssessment != "" && result.DecisionReason == "retry_wait" {
		// A validated supervisory recovery uses the existing policy and allowance.
		// It neither requires nor manufactures an approval for strict ceilings.
		return nil
	}
	var data []byte
	err := tx.QueryRowContext(ctx, `SELECT evidence FROM flow_events WHERE project=? AND run_id=? AND json_extract(evidence,'$.Resumed')=1 ORDER BY sequence DESC LIMIT 1`, q.Project, run).Scan(&data)
	if err != nil {
		return err
	}
	var receipt ResumeReceipt
	if err = json.Unmarshal(data, &receipt); err != nil {
		return err
	}
	q.BudgetReference = receipt.BudgetReference
	return nil
}

func loadIntegrationReentryLineage(ctx context.Context, tx *sql.Tx, q *ExecutionRequest) error {
	var data []byte
	err := tx.QueryRowContext(ctx, `SELECT evidence FROM flow_events WHERE project=? AND entity_id=? AND json_extract(evidence,'$.Kind')='integration_reentry' ORDER BY sequence DESC LIMIT 1`, q.Project, q.WorkUnit).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var lineage integrationReentryLineage
	if err = json.Unmarshal(data, &lineage); err != nil {
		return err
	}
	if lineage.Kind != "integration_reentry" || blank(lineage.SourceRun) || !validIntegrationKey(lineage.BudgetReference) {
		return &IntegrityError{q.WorkUnit, "invalid integration reentry lineage"}
	}
	q.ContinuationRun, q.BudgetReference = lineage.SourceRun, lineage.BudgetReference
	return nil
}

func inheritClaimContinuation(ctx context.Context, tx *sql.Tx, q *ExecutionRequest, run string) error {
	var data []byte
	err := tx.QueryRowContext(ctx, `SELECT evidence FROM flow_events WHERE project=? AND run_id=? AND json_extract(evidence,'$.Request.RunID')=? ORDER BY sequence LIMIT 1`, q.Project, run, run).Scan(&data)
	if err != nil {
		return err
	}
	var receipt ClaimReceipt
	if err = json.Unmarshal(data, &receipt); err != nil {
		return err
	}
	if receipt.Request == nil {
		return &IntegrityError{Detail: "missing immutable claim request"}
	}
	q.ReplacedRuns = append(append([]string(nil), receipt.Request.ReplacedRuns...), run)
	q.ContinuationRun = receipt.Request.ContinuationRun
	q.Checkpoint = receipt.Request.Checkpoint
	q.RemainingWork = receipt.Request.RemainingWork
	q.BudgetReference = receipt.Request.BudgetReference
	q.FreshRecovery = receipt.Request.FreshRecovery
	return nil
}

func loadTaskCompletionRestartLineage(ctx context.Context, tx *sql.Tx, q *ExecutionRequest) error {
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT evidence FROM flow_events WHERE project=? AND entity_id=? AND json_extract(evidence,'$.Kind') IN ('task_completion_restart','task_requirements_recovery') ORDER BY sequence DESC LIMIT 1`, q.Project, q.WorkUnit).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var receipt TaskCompletionRecoveryReceipt
	if err = json.Unmarshal(raw, &receipt); err != nil {
		return err
	}
	b := receipt.Recovery
	if receipt.WorkUnit != q.WorkUnit || b.Project != string(q.Project) || b.Goal != string(q.Goal) || b.Task != string(q.Task) || b.DecisionID == "" {
		return &IntegrityError{q.WorkUnit, "invalid fresh work lineage"}
	}
	q.FreshRecovery = &b
	return nil
}

// Changed fixed material has new work identity, while the authorized command
// pins the original checkpoint/accounting continuation. This is not Session
// selection: context reuse or fresh perspective is bound independently.
func loadRegisteredWorkContinuation(ctx context.Context, tx *sql.Tx, q *ExecutionRequest) error {
	if q.FreshRecovery != nil {
		return loadIntegrationReentryLineage(ctx, tx, q)
	}
	u, err := readWorkUnit(ctx, tx, q.Project, q.WorkflowRun, q.WorkUnit)
	if err != nil {
		return err
	}
	var source string
	if u.InvestigationContinuation != nil {
		source = u.InvestigationContinuation.SourceRun
	}
	if u.PrerequisiteContinuation != nil {
		source = u.PrerequisiteContinuation.SourceRun
	}
	if source == "" {
		return loadIntegrationReentryLineage(ctx, tx, q)
	}
	var raw, origin []byte
	err = tx.QueryRowContext(ctx, `SELECT r.result,e.origin FROM flow_execution_records r JOIN flow_executions e ON e.project=r.project AND e.id=r.id WHERE r.project=? AND r.id=? AND r.workflow_id=?`, q.Project, source, q.WorkflowRun).Scan(&raw, &origin)
	if err != nil {
		return err
	}
	var result SettleCommand
	var prior ExecutionRequest
	if err = json.Unmarshal(raw, &result); err != nil {
		return err
	}
	if err = json.Unmarshal(origin, &prior); err != nil {
		return err
	}
	if prior.WorkUnit != u.SourceWork || prior.Task != q.Task {
		return ErrStaleRun
	}
	q.ContinuationRun, q.Checkpoint, q.RemainingWork = source, result.Checkpoint, result.RemainingWork
	q.BudgetReference = prior.BudgetReference
	return nil
}
