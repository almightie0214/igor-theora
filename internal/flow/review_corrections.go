package flow

import (
	"context"
)

// PrepareReviewCorrections authenticates an automatic triage claim's exact
// accepted Review and implementation. Findings remain unverified work inputs.
// Studio supplies only the opaque Run matching the implementation producer.
func (r Root) PrepareReviewCorrections(ctx context.Context, q ExecutionRequest, implementationRun, sourceexecution string) (FixAssignment, error) {
	m, err := r.ReadClaimMaterial(ctx, q)
	if err != nil {
		return FixAssignment{}, err
	}
	if m.WorkUnit.ReviewTriage == nil || m.WorkUnit.ReviewTriage.Conflict != nil {
		return FixAssignment{}, ErrDevelopmentContract
	}
	return prepareReviewFixAssignment(q, m, implementationRun, sourceexecution)
}

// PrepareFixAssignment is the single deterministic assignment-producer boundary.
// Review-backed work preserves the existing Review contract; conflict-backed work
// authenticates the Flow-sealed common Investigation source without inventing a
// Review verdict or findings.
func (r Root) PrepareFixAssignment(ctx context.Context, q ExecutionRequest, implementationRun, sourceexecution string) (FixAssignment, error) {
	m, err := r.ReadClaimMaterial(ctx, q)
	if err != nil {
		return FixAssignment{}, err
	}
	if m.WorkUnit.ReviewTriage == nil {
		return FixAssignment{}, ErrDevelopmentContract
	}
	if m.WorkUnit.ReviewTriage.Gate != "" {
		return prepareGateFixAssignment(q, m, implementationRun, sourceexecution)
	}
	if m.WorkUnit.ReviewTriage.Conflict == nil {
		return prepareReviewFixAssignment(q, m, implementationRun, sourceexecution)
	}
	return prepareConflictFixAssignment(q, m, implementationRun, sourceexecution)
}

func prepareGateFixAssignment(q ExecutionRequest, m ClaimMaterial, implementationRun, sourceexecution string) (FixAssignment, error) {
	var report ReviewGateEvidence
	if err := decodeReviewJSON(m.Inputs["gate"].Payload, &report); err != nil {
		return FixAssignment{}, err
	}
	implementation := m.Inputs["implementation"]
	l := FixLineage{Project: string(q.Project), Goal: string(q.Goal), Task: string(q.Task), SourceRun: m.Inputs["gate"].Binding.ProducerRun, PreviousRun: implementationRun, PreviousExecution: sourceexecution, FinalizationExecution: implementation.Binding.ProducerRun, ImplementationDigest: implementation.Digest}
	return NewGateFixAssignment(report, l, m.WorkUnit.ReviewTriage.Round)
}

func prepareReviewFixAssignment(q ExecutionRequest, m ClaimMaterial, implementationRun, sourceexecution string) (FixAssignment, error) {
	var review ReviewVerdict
	if err := decodeReviewJSON(m.Inputs["review"].Payload, &review); err != nil {
		return FixAssignment{}, err
	}
	implementation := m.Inputs["implementation"]
	l := FixLineage{Project: string(q.Project), Goal: string(q.Goal), Task: string(q.Task), SourceRun: m.Inputs["review"].Binding.ProducerRun, PreviousRun: implementationRun, PreviousExecution: sourceexecution, FinalizationExecution: implementation.Binding.ProducerRun, ImplementationDigest: implementation.Digest}
	return NewFixAssignment(review, l, m.WorkUnit.ReviewTriage.Round)
}

func prepareConflictFixAssignment(q ExecutionRequest, m ClaimMaterial, implementationRun, sourceexecution string) (FixAssignment, error) {
	t := m.WorkUnit.ReviewTriage
	if t == nil || t.Conflict == nil {
		return FixAssignment{}, ErrConflictRepair
	}
	a := t.Conflict.Assignment
	if !matchesConflictFixAssignmentRequest(q, *t, a, implementationRun, sourceexecution) {
		return FixAssignment{}, ErrConflictRepair
	}
	if !matchesConflictProposalInput(m, a) {
		return FixAssignment{}, ErrConflictRepair
	}
	if !matchesConflictImplementationInput(m, a) {
		return FixAssignment{}, ErrConflictRepair
	}
	expected, err := NewConflictFixAssignment(*a.Conflict, a.Lineage, a.Round, a.Mode)
	if err != nil || expected.Mode != a.Mode || expected.Round != a.Round {
		return FixAssignment{}, ErrConflictRepair
	}
	return expected, nil
}

func matchesConflictFixAssignmentRequest(q ExecutionRequest, t ReviewTriageMaterial, a FixAssignment, implementationRun, sourceexecution string) bool {
	return a.Conflict != nil &&
		a.Review == nil &&
		a.Gate == nil &&
		a.Round == t.Round &&
		a.Lineage.Project == string(q.Project) &&
		a.Lineage.Goal == string(q.Goal) &&
		a.Lineage.Task == string(q.Task) &&
		a.Lineage.PreviousRun == implementationRun &&
		a.Lineage.PreviousExecution == sourceexecution
}

func matchesConflictProposalInput(m ClaimMaterial, a FixAssignment) bool {
	proposal, ok := m.Inputs["proposal"]
	return ok &&
		proposal.Binding.ID == a.Conflict.ProposalArtifact &&
		proposal.Binding.ProducerRun == a.Conflict.AnalysisRun &&
		proposal.Digest == a.Conflict.ProposalDigest
}

func matchesConflictImplementationInput(m ClaimMaterial, a FixAssignment) bool {
	implementation, ok := m.Inputs["implementation"]
	return ok &&
		implementation.Binding.ProducerRun == a.Lineage.FinalizationExecution &&
		implementation.Digest == a.Lineage.ImplementationDigest
}
