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
	if m.Node.ReviewTriage == nil {
		return FixAssignment{}, ErrDevelopmentContract
	}
	var review ReviewVerdict
	if err := decodeReviewJSON(m.Inputs["review"].Payload, &review); err != nil {
		return FixAssignment{}, err
	}
	implementation := m.Inputs["implementation"]
	l := FixLineage{Project: string(q.Project), Goal: string(q.Goal), Task: string(q.Task), SourceRun: m.Inputs["review"].Binding.ProducerRun, PreviousRun: implementationRun, PreviousNodeRun: sourceNodeRun, FinalizationNodeRun: implementation.Binding.ProducerRun, ImplementationDigest: implementation.Digest}
	return NewFixAssignment(review, l, m.Node.ReviewTriage.Round)
}
