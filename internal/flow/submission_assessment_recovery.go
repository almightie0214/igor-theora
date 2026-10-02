package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

// A supervisor can request context recovery before the retained worker receives
// the current submission correction. Only this authenticated no-start lineage
// may continue the same work after its ordinary retry allowance is consumed.
func resumeSubmissionAssessmentRecovery(ctx context.Context, tx *sql.Tx, c TaskCompletionRecoveryCommand, q ExecutionRequest) (ResumeReceipt, error) {
	var out ResumeReceipt
	if !submissionAssessmentOwnerReady(c) {
		return out, ErrResumeDenied
	}
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT result FROM flow_execution_records WHERE project=? AND id=?`, q.Project, q.RunID).Scan(&raw); err != nil {
		return out, err
	}
	var result SettleCommand
	if json.Unmarshal(raw, &result) != nil {
		return out, ErrInvalidResult
	}
	if !submissionAssessmentStop(result, q) || !submissionAssessmentPreflightMatches(result, c.OwnerEvidence.PreflightStop) {
		return out, ErrResumeDenied
	}
	prior, err := readSubmissionRecoveryOrigin(ctx, tx, q, q.RunID)
	if err != nil {
		return out, err
	}
	evidence, err := readSubmissionRecoveryLineage(ctx, tx, prior)
	if err != nil {
		return out, err
	}
	if evidence == nil {
		return out, ErrResumeDenied
	}
	if err = validateSubmissionRecoveryAssessment(ctx, tx, prior, result); err != nil {
		return out, err
	}
	return ResumeReceipt{Resumed: true, RunID: q.RunID, BudgetReference: prior.BudgetReference}, nil
}

func submissionAssessmentPreflightMatches(result SettleCommand, fact *TaskCompletionPreflightStop) bool {
	return fact != nil && fact.SourceRun == result.RunID && fact.AgentRun == result.AgentRun && fact.TokenAssessment == result.TokenAssessment && fact.ManifestDigest == result.ManifestDigest && fact.ManifestDigest != ([32]byte{})
}

func submissionAssessmentOwnerReady(c TaskCompletionRecoveryCommand) bool {
	return (c.Stage == DevelopmentImplement || c.Stage == DevelopmentFix) && c.OwnerEvidence != nil && c.OwnerEvidence.ContinuationReady && c.OwnerEvidence.FreshEligible
}

func submissionAssessmentStop(result SettleCommand, q ExecutionRequest) bool {
	return result.Project == q.Project && result.RunID == q.RunID && result.Class == "budget_exhausted" && result.EffectState == "settled" && len(result.Checkpoint) != 0 && result.TokenAssessment != "" && result.AgentRun != "" && result.Prerequisite == nil && result.Stop == nil && result.Outcome == ""
}

func validateSubmissionRecoveryAssessment(ctx context.Context, tx *sql.Tx, q ExecutionRequest, result SettleCommand) error {
	var requestRaw, receiptRaw []byte
	if err := tx.QueryRowContext(ctx, `SELECT request,receipt FROM flow_token_allocations WHERE project=? AND workflow=? AND event=? AND run_id=?`, q.Project, q.WorkflowRun, result.TokenAssessment, q.RunID).Scan(&requestRaw, &receiptRaw); err != nil {
		return errors.Join(ErrIntegrationReconciliationRequired, err)
	}
	var request budgetplan.Request
	var grant budgetplan.Grant
	if json.Unmarshal(requestRaw, &request) != nil || json.Unmarshal(receiptRaw, &grant) != nil {
		return ErrInvalidResult
	}
	if grant.Assessment.State != "recovery_required" {
		return ErrResumeDenied
	}
	if request.ID != result.TokenAssessment || request.Observation.Run != result.AgentRun {
		return ErrIntegrationReconciliationRequired
	}
	expected, err := budgetplan.Decide(request, grant.Assessment)
	if err != nil || !reflect.DeepEqual(expected, grant) {
		return errors.Join(ErrIntegrationReconciliationRequired, err)
	}
	return nil
}
