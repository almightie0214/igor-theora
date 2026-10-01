package studio

import (
	"context"
	"database/sql"
	"encoding/json"
)

// SubmissionRecoveryEvidence is the exact Flow owner projection supplied by
// Bridge. It neither changes a historical result nor approves token allocation.
type SubmissionRecoveryEvidence struct {
	WorkflowRun, WorkUnit, SourceRun, OutputContract     string
	ResultDigest, ContinuationReceipt, NotStartedReceipt [32]byte
}

func validSubmissionRecoveryRequest(q *WorkExecutionRequest) bool {
	e := q.SubmissionRecovery
	return e.WorkflowRun == q.WorkflowRun && e.WorkUnit == q.WorkUnit && validKey(e.SourceRun) && e.ResultDigest != ([32]byte{}) && e.ContinuationReceipt != ([32]byte{}) && e.NotStartedReceipt != ([32]byte{}) && (e.OutputContract == "implementation_result" || e.OutputContract == "revised_artifact")
}

func validateSubmissionRecoveryCrew(a AdmissionSnapshot) error {
	q := a.Origin.WorkExecution
	if q == nil || q.SubmissionRecovery == nil {
		return nil
	}
	var crew struct{ Role struct{ ID, Output string } }
	if json.Unmarshal(a.Crew, &crew) != nil || !validSubmissionRecoveryRequest(q) {
		return ErrConflict
	}
	contract := ""
	switch crew.Role.ID {
	case "implementer":
		contract = "implementation_result"
	case "fixer":
		contract = "revised_artifact"
	}
	if contract == "" || crew.Role.Output != contract || q.SubmissionRecovery.OutputContract != contract {
		return ErrConflict
	}
	return nil
}

// These are current mechanical submission rules, not supervisory advice. The
// previous output still needs correction and current owner validation.
type tokenSubmissionRecovery struct {
	OwnerEvidence                                     SubmissionRecoveryEvidence
	RequiredFields                                    [3]string
	OptionalFields                                    [1]string
	ExcludedInventoryFields                           [2]string
	AllTrackedAndNonignoredChangesRequired            bool
	IgnoredInventoryAcknowledgmentRequiredWhenPresent bool
	IgnoredUntrackedContentsSubmitted                 bool
	CorrectionRequired                                bool
	CurrentOwnerValidationRequired                    bool
	DurableScopeCorrectionBeforeGitEffects            bool
	PriorOutputAccepted                               bool
	CurrentOutputAccepted                             bool
	PriorOutputPresent                                bool
	PriorSubmittedPathsPresent                        bool
	PriorExcludedInventoryAcknowledgmentPresent       bool
}

func currentSubmissionRecovery(q *WorkExecutionRequest, output *LoopOutput) *tokenSubmissionRecovery {
	if q == nil || q.SubmissionRecovery == nil {
		return nil
	}
	return &tokenSubmissionRecovery{OwnerEvidence: *q.SubmissionRecovery, RequiredFields: [3]string{"contract", "summary", "submitted_paths"}, OptionalFields: [1]string{"excluded_inventory"}, ExcludedInventoryFields: [2]string{excludedInventorySchema[0].Name, excludedInventorySchema[1].Name}, AllTrackedAndNonignoredChangesRequired: true, IgnoredInventoryAcknowledgmentRequiredWhenPresent: true, CorrectionRequired: output == nil, CurrentOutputAccepted: output != nil, CurrentOwnerValidationRequired: true, DurableScopeCorrectionBeforeGitEffects: true}
}

func readTokenSubmissionRecovery(ctx context.Context, tx *sql.Tx, q *WorkExecutionRequest, output *LoopOutput) (*tokenSubmissionRecovery, error) {
	out := currentSubmissionRecovery(q, output)
	if out == nil {
		return nil, nil
	}
	m, err := replacementManifest(ctx, tx, q.Project, out.OwnerEvidence.SourceRun)
	if err != nil {
		return nil, err
	}
	if err = validateRetainedWorkExecution(ctx, tx, m, q.Project, out.OwnerEvidence.SourceRun); err != nil {
		return nil, err
	}
	p := m.Admission.Origin.WorkExecution
	if [4]string{p.Goal, p.Task, p.WorkflowRun, p.WorkUnit} != [4]string{q.Goal, q.Task, q.WorkflowRun, q.WorkUnit} {
		return nil, ErrConflict
	}
	var raw []byte
	if err = tx.QueryRowContext(ctx, `SELECT result FROM studio_loops WHERE run_id=?`, m.ID).Scan(&raw); err != nil {
		return nil, err
	}
	var result LoopResult
	if json.Unmarshal(raw, &result) != nil || result.Run != m.ID || result.ManifestDigest != m.Digest {
		return nil, ErrConflict
	}
	if result.Output != nil {
		out.PriorOutputPresent = true
		out.PriorSubmittedPathsPresent = result.Output.SubmittedPaths != nil
		out.PriorExcludedInventoryAcknowledgmentPresent = result.Output.ExcludedInventory != nil
	}
	return out, nil
}
