package bridge

import (
	"context"
	"errors"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// PreparationArtifact carries either a valid candidate or retained conflict,
// never both. Operational failures stay on the normal executor error path.
type PreparationArtifact = flow.DevelopmentPrepareEvidence

// PrepareIntegrationEvidence validates and converts Studio executor evidence.
// Flow owns the result envelope and clean/conflict business interpretation.
func PrepareIntegrationEvidence(ctx context.Context, q flow.ExecutionRequest, c studio.CandidateCommand, port studio.WorktreeLeasePort) (flow.DevelopmentPrepareEvidence, error) {
	expected := studio.WorktreeOrigin{Project: string(q.Project), Goal: string(q.Goal), Task: string(q.Task), WorkUnit: string(q.WorkUnit), RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}
	if c.Workspace.Origin != expected {
		return flow.DevelopmentPrepareEvidence{}, studio.ErrConflict
	}
	for _, name := range []string{"implementation", "target"} {
		input, ok := q.Inputs[name]
		if !ok || input.Project != q.Project || input.ID == "" {
			return flow.DevelopmentPrepareEvidence{}, studio.ErrConflict
		}
	}
	ref, err := studio.PrepareCandidate(ctx, c, port)
	return preparationEvidence(q, ref, err)
}

func preparationEvidence(q flow.ExecutionRequest, ref studio.CandidateReference, err error) (flow.DevelopmentPrepareEvidence, error) {
	evidence := flow.DevelopmentPrepareEvidence{Candidate: new(flow.ReviewCandidateReference(ref))}
	if err != nil {
		var failure *studio.PreparationFailure
		if !errors.As(err, &failure) || failure.Evidence.Kind != "integration_conflict" {
			return flow.DevelopmentPrepareEvidence{}, err
		}
		e := failure.Evidence
		normalized := flow.IntegrationConflictEvidence{
			PreparationRun: q.RunID, IntegrationBranchRef: e.IntegrationBranchRef, Head: e.Head,
			ImplementationCommit: e.ImplementationCommit, MergeBases: e.MergeBases,
			Strategy: e.Strategy, Effect: e.Effect,
			Reference: flow.ConflictReference{Object: failure.Reference.Object, Digest: failure.Reference.Digest},
		}
		evidence = flow.DevelopmentPrepareEvidence{Conflict: new(flow.ConflictReference(failure.Reference)), ConflictEvidence: &normalized}
	}
	return evidence, nil
}
