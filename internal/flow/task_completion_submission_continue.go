package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
)

// A submission no-start confirmation settles its effect, not the immutable
// unknown Run result. Only TaskCompletion's current Start and Studio evidence
// can release that source's occupancy and continue its original work.
func resumeUnsealedSubmission(ctx context.Context, tx *sql.Tx, c TaskCompletionRecoveryCommand, q ExecutionRequest) (ResumeReceipt, error) {
	var out ResumeReceipt
	var result SettleCommand
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT result FROM flow_execution_records WHERE project=? AND id=?`, c.Project, c.SourceRun).Scan(&raw); err != nil {
		return out, err
	}
	if json.Unmarshal(raw, &result) != nil {
		return out, ErrInvalidResult
	}
	if result.Class != "effect_unknown" || result.EffectState != "unknown" || (c.Stage != DevelopmentImplement && c.Stage != DevelopmentFix) {
		return out, ErrResumeDenied
	}
	if err := validateUnsealedSubmissionConfirmation(ctx, tx, c); err != nil {
		return out, err
	}
	if !validUnsealedSubmissionResult(result, c.OwnerEvidence) {
		return out, ErrIntegrationReconciliationRequired
	}
	unknown, err := unresolvedObservedCalls(ctx, tx, c.Project, c.SourceRun)
	if err != nil || unknown {
		return out, errors.Join(ErrIntegrationReconciliationRequired, err)
	}
	epoch, claim, eligible, err := taskCompletionNoSendClaim(ctx, tx, c)
	if err != nil || !eligible {
		return out, errors.Join(ErrIntegrationReconciliationRequired, err)
	}
	if err = releaseTaskCompletionNoSendOccupancy(ctx, tx, c, epoch, claim); err != nil {
		return out, err
	}
	return ResumeReceipt{Resumed: true, RunID: q.RunID}, nil
}

func validUnsealedSubmissionResult(result SettleCommand, owner *TaskCompletionOwnerEvidence) bool {
	return owner != nil && owner.ContinuationReady && owner.FreshEligible && len(result.Checkpoint) != 0 && result.Stop == nil && result.Prerequisite == nil && result.Outcome == ""
}

func validateUnsealedSubmissionConfirmation(ctx context.Context, tx *sql.Tx, c TaskCompletionRecoveryCommand) error {
	source, err := readExecutionOperationSource(ctx, tx, c.Project, c.SourceRun, "seal-submission")
	if errors.Is(err, sql.ErrNoRows) {
		return ErrResumeDenied
	}
	if err != nil {
		return errors.Join(ErrIntegrationReconciliationRequired, err)
	}
	if !unsealedSubmissionSourceMatches(source, c) {
		return ErrIntegrationReconciliationRequired
	}
	var raw, digest []byte
	if err = tx.QueryRowContext(ctx, `SELECT current_claim,receipt_digest FROM flow_execution_operation_confirmations WHERE project=? AND run_id=? AND operation_id='seal-submission'`, c.Project, c.SourceRun).Scan(&raw, &digest); err != nil {
		return errors.Join(ErrIntegrationReconciliationRequired, err)
	}
	var confirmed ConfirmExecutionOperationCommand
	if json.Unmarshal(raw, &confirmed) != nil || confirmed.Source == nil || !confirmed.NotStarted || confirmed.Receipt == ([32]byte{}) || !equalDigest(digest, confirmed.Receipt) {
		return ErrIntegrationReconciliationRequired
	}
	if !unsealedSubmissionConfirmationMatches(source, confirmed) {
		return ErrIntegrationReconciliationRequired
	}
	return nil
}

func unsealedSubmissionSourceMatches(source ExecutionOperationSource, c TaskCompletionRecoveryCommand) bool {
	q := source.Request
	return [4]string{string(q.Goal), string(q.Task), q.WorkflowRun, string(q.WorkUnit)} == [4]string{string(c.Goal), string(c.Task), c.ExpectedWorkflowRun, string(c.SourceWork)} && source.RunState == "suspended" && source.Stage == c.Stage && source.Operation.State == "settled" && source.ResultDigest == c.ResultDigest
}

func unsealedSubmissionConfirmationMatches(source ExecutionOperationSource, confirmed ConfirmExecutionOperationCommand) bool {
	observed := *confirmed.Source
	operation := observed.Operation
	// Runtime epoch and operation settlement can advance after acceptance.
	// The immutable origin, result, material and source claim must still match.
	observed.RuntimeEpoch, observed.Operation.State = source.RuntimeEpoch, source.Operation.State
	return [4]string{string(confirmed.Project), confirmed.RunID, confirmed.Operation.ID, confirmed.Operation.Key} == [4]string{string(source.Request.Project), source.Request.RunID, source.Operation.ID, source.Operation.Key} && operation == confirmed.Operation && reflect.DeepEqual(observed, source)
}

// An accepted TaskCompletion continuation supplies lineage independently of
// the source's historical unknown result. It does not change that result or
// authorize a replay of the old Run's operation identity.
func loadUnsealedSubmissionContinuation(ctx context.Context, tx *sql.Tx, q *ExecutionRequest, run string, result SettleCommand) (bool, error) {
	if result.Class != "effect_unknown" || result.EffectState != "unknown" {
		return false, nil
	}
	var raw, digest, claim []byte
	err := tx.QueryRowContext(ctx, `SELECT e.evidence,r.result_digest,o.claim FROM flow_events e
 JOIN flow_execution_records r ON r.project=e.project AND r.id=e.run_id
 JOIN flow_execution_operations o ON o.project=r.project AND o.run_id=r.id AND o.operation_id='seal-submission'
 WHERE e.project=? AND e.run_id=? AND json_extract(e.evidence,'$.Kind')='task_completion_continue'
 ORDER BY e.sequence DESC LIMIT 1`, q.Project, run).Scan(&raw, &digest, &claim)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var receipt TaskCompletionRecoveryReceipt
	if json.Unmarshal(raw, &receipt) != nil {
		return false, ErrInvalidResult
	}
	var original ExecutionRequest
	if json.Unmarshal(claim, &original) != nil || !submissionContinuationMatches(*q, run, receipt, original, digest) {
		return false, ErrStaleRun
	}
	q.ContinuationRun, q.Checkpoint, q.RemainingWork = run, result.Checkpoint, result.RemainingWork
	q.BudgetReference = original.BudgetReference
	return true, nil
}

func submissionContinuationMatches(q ExecutionRequest, run string, receipt TaskCompletionRecoveryReceipt, original ExecutionRequest, digest []byte) bool {
	c := receipt.Command
	scope := [5]string{string(q.Project), string(q.Goal), string(q.Task), string(q.WorkUnit), run}
	commandScope := [5]string{string(c.Project), string(c.Goal), string(c.Task), string(c.SourceWork), c.SourceRun}
	originScope := [5]string{string(original.Project), string(original.Goal), string(original.Task), string(original.WorkUnit), original.RunID}
	return receipt.Continued && receipt.SubmissionNotStarted && receipt.SourceRun == run && receipt.WorkUnit == q.WorkUnit && receipt.WorkflowRun == q.WorkflowRun && original.WorkflowRun == q.WorkflowRun && scope == commandScope && scope == originScope && equalDigest(digest, c.ResultDigest) && (c.Stage == DevelopmentImplement || c.Stage == DevelopmentFix)
}
