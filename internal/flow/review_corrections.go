package flow

import (
	"context"
)

// PrepareReviewCorrections authenticates an automatic triage claim's exact
// accepted Review and implementation. Findings remain unverified work inputs.
// Studio supplies only the opaque Run matching the implementation producer.
func (r Root) PrepareReviewCorrections(ctx context.Context, q ExecutionRequest, implementationRun, sourceNodeRun string) (FixAssignment, error) {
	m, err := r.ReadClaimMaterial(ctx, q)
	if err != nil {
		return FixAssignment{}, err
	}
	if m.Node.ReviewTriage == nil || m.Node.ReviewTriage.Conflict != nil {
		return FixAssignment{}, ErrDevelopmentContract
	}
	return prepareReviewFixAssignment(q, m, implementationRun, sourceNodeRun)
}

// PrepareFixAssignment is the single deterministic assignment-producer boundary.
// Review-backed work preserves the existing Review contract; conflict-backed work
// authenticates the Flow-sealed common Investigation source without inventing a
// Review verdict or findings.
func (r Root) PrepareFixAssignment(ctx context.Context, q ExecutionRequest, implementationRun, sourceNodeRun string) (FixAssignment, error) {
	m, err := r.ReadClaimMaterial(ctx, q)
	if err != nil {
		return FixAssignment{}, err
	}
	if m.Node.ReviewTriage == nil {
		return FixAssignment{}, ErrDevelopmentContract
	}
	if m.Node.ReviewTriage.Conflict == nil {
		return prepareReviewFixAssignment(q, m, implementationRun, sourceNodeRun)
	}
	return prepareConflictFixAssignment(q, m, implementationRun, sourceNodeRun)
}

func prepareReviewFixAssignment(q ExecutionRequest, m ClaimMaterial, implementationRun, sourceNodeRun string) (FixAssignment, error) {
	var review ReviewVerdict
	if err := decodeReviewJSON(m.Inputs["review"].Payload, &review); err != nil {
		return FixAssignment{}, err
	}
	implementation := m.Inputs["implementation"]
	l := FixLineage{Project: string(q.Project), Goal: string(q.Goal), Task: string(q.Task), SourceRun: m.Inputs["review"].Binding.ProducerRun, PreviousRun: implementationRun, PreviousNodeRun: sourceNodeRun, FinalizationNodeRun: implementation.Binding.ProducerRun, ImplementationDigest: implementation.Digest}
	return NewFixAssignment(review, l, m.Node.ReviewTriage.Round)
}

func prepareConflictFixAssignment(q ExecutionRequest, m ClaimMaterial, implementationRun, sourceNodeRun string) (FixAssignment, error) {
	t := m.Node.ReviewTriage
	if t == nil || t.Conflict == nil {
		return FixAssignment{}, ErrConflictRepair
	}
	a := t.Conflict.Assignment
	if a.Conflict == nil || a.Review != nil || a.Round != t.Round || a.Lineage.Project != string(q.Project) || a.Lineage.Goal != string(q.Goal) || a.Lineage.Task != string(q.Task) || a.Lineage.PreviousRun != implementationRun || a.Lineage.PreviousNodeRun != sourceNodeRun {
		return FixAssignment{}, ErrConflictRepair
	}
	proposal, ok := m.Inputs["proposal"]
	if !ok || proposal.Binding.ID != a.Conflict.ProposalArtifact || proposal.Binding.ProducerRun != a.Conflict.AnalysisRun || proposal.Digest != a.Conflict.ProposalDigest {
		return FixAssignment{}, ErrConflictRepair
	}
	implementation, ok := m.Inputs["implementation"]
	if !ok || implementation.Binding.ProducerRun != a.Lineage.FinalizationNodeRun || implementation.Digest != a.Lineage.ImplementationDigest {
		return FixAssignment{}, ErrConflictRepair
	}
	expected, err := NewConflictFixAssignment(*a.Conflict, a.Lineage, a.Round, a.Mode)
	if err != nil || expected.Mode != a.Mode || expected.Round != a.Round {
		return FixAssignment{}, ErrConflictRepair
	}
	return expected, nil
}
