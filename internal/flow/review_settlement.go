package flow

import (
	"context"
	"database/sql"
)

// The fixed Flow inputs, not reviewer assertions or mutable external files, are
// authority for acceptance. This runs before any success/expansion is persisted.
func validateDevelopmentReview(ctx context.Context, tx *sql.Tx, b GoalBundle, q ExecutionRequest, c SettleCommand) error {
	binding, _ := developmentBinding(lineageTask(b, q.Task).Workflow, q.WorkUnit)
	if binding.Stage != DevelopmentReview {
		return nil
	}
	gateInput, err := readClaimArtifact(ctx, tx, q.Project, q.Inputs["gate"])
	if err != nil {
		return err
	}
	var gate ReviewGateEvidence
	if err = decodeReviewJSON(gateInput.Payload, &gate); err != nil {
		return err
	}
	if !validReviewBinding(gate.Binding) || gate.Outcome != "pass" && gate.Outcome != "hard_violation" {
		return ErrInvalidResult
	}
	preparation, err := readClaimArtifact(ctx, tx, q.Project, q.Inputs["preparation"])
	if err != nil {
		return err
	}
	// Matches the preparation_result envelope without importing Studio into Flow.
	var prepared struct {
		Candidate *ReviewCandidateReference
		Conflict  any
	}
	if err = decodeReviewJSON(preparation.Payload, &prepared); err != nil {
		return err
	}
	if prepared.Candidate == nil || prepared.Conflict != nil || *prepared.Candidate != gate.Binding.Candidate {
		return ErrInvalidResult
	}
	if len(c.Outputs) != 1 {
		return ErrInvalidResult
	}
	return validateReviewVerdict(c.Outputs[0].Payload, c.Outcome, gate)
}
