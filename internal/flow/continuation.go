package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// Explicit resumed results supersede the latest claim's binding. Otherwise the
// latest immutable claim carries the admitted continuation, without history search.
func loadContinuation(ctx context.Context, tx *sql.Tx, q *ExecutionRequest) error {
	if err := loadTaskCompletionRestartLineage(ctx, tx, q); err != nil {
		return err
	}
	var data []byte
	var run string
	err := tx.QueryRowContext(ctx, `SELECT id,result FROM flow_runs WHERE project=? AND graph_id=? AND graph_revision<=? AND node_id=? ORDER BY graph_revision DESC,ordinal DESC LIMIT 1`, q.Project, q.ExecutionGraph.ID, q.ExecutionGraph.Revision, q.Node).Scan(&run, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return loadIntegrationReentryLineage(ctx, tx, q)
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
	if result.Class != "parked" && result.Class != "budget_exhausted" {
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
	err = tx.QueryRowContext(ctx, `SELECT evidence FROM flow_events WHERE project=? AND run_id=? AND json_extract(evidence,'$.Resumed')=1 ORDER BY sequence DESC LIMIT 1`, q.Project, run).Scan(&data)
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
	err := tx.QueryRowContext(ctx, `SELECT evidence FROM flow_events WHERE project=? AND entity_id=? AND json_extract(evidence,'$.Kind')='integration_reentry' ORDER BY sequence DESC LIMIT 1`, q.Project, q.Node).Scan(&data)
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
		return &IntegrityError{q.Node, "invalid integration reentry lineage"}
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
	err := tx.QueryRowContext(ctx, `SELECT evidence FROM flow_events WHERE project=? AND entity_id=? AND json_extract(evidence,'$.Kind')='task_completion_restart' ORDER BY sequence DESC LIMIT 1`, q.Project, q.Node).Scan(&raw)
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
	if receipt.Implement != q.Node || b.Project != string(q.Project) || b.Goal != string(q.Goal) || b.Task != string(q.Task) || b.DecisionID == "" {
		return &IntegrityError{q.Node, "invalid fresh work lineage"}
	}
	q.FreshRecovery = &b
	return nil
}
