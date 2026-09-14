package bridge

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"sort"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// PreparationArtifact carries either a valid candidate or retained conflict,
// never both. Operational failures stay on the normal executor error path.
type PreparationArtifact struct {
	Candidate        *studio.CandidateReference          `json:",omitempty"`
	Conflict         *studio.PreparationFailureReference `json:",omitempty"`
	ConflictEvidence *flow.IntegrationConflictEvidence   `json:",omitempty"`
}

// PrepareIntegrationArtifact is trusted executor composition, not scheduling or
// settlement. Flow owns the target reservation and workspace/effect leases. A
// conflict selects integration_conflict park through the development contract;
// it does NOT settle quarantined effects or authorize resource release/replay.
func PrepareIntegrationArtifact(ctx context.Context, q flow.ExecutionRequest, c studio.CandidateCommand, port studio.WorktreeLeasePort) (flow.DevelopmentOutcome, flow.ArtifactOutput, error) {
	expected := studio.WorktreeOrigin{Project: string(q.Project), Goal: string(q.Goal), Task: string(q.Task), Node: string(q.Node), RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}
	if c.Workspace.Origin != expected {
		return "", flow.ArtifactOutput{}, studio.ErrConflict
	}
	sources := []string{}
	seen := map[string]bool{}
	for _, name := range []string{"implementation", "target"} {
		input, ok := q.Inputs[name]
		if !ok || input.Project != q.Project || input.ID == "" {
			return "", flow.ArtifactOutput{}, studio.ErrConflict
		}
		if !seen[input.ID] {
			sources = append(sources, input.ID)
			seen[input.ID] = true
		}
	}
	sort.Strings(sources)
	ref, err := studio.PrepareCandidate(ctx, c, port)
	outcome, payload := flow.DevelopmentClean, PreparationArtifact{Candidate: &ref}
	if err != nil {
		var failure *studio.PreparationFailure
		if !errors.As(err, &failure) || failure.Evidence.Kind != "integration_conflict" {
			return "", flow.ArtifactOutput{}, err
		}
		e := failure.Evidence
		normalized := flow.IntegrationConflictEvidence{
			PreparationRun: q.RunID, IntegrationBranchRef: e.IntegrationBranchRef, Head: e.Head,
			ImplementationCommit: e.ImplementationCommit, MergeBases: e.MergeBases,
			Strategy: e.Strategy, Effect: e.Effect,
			Reference: flow.ConflictReference{Object: failure.Reference.Object, Digest: failure.Reference.Digest},
		}
		outcome, payload = flow.DevelopmentConflict, PreparationArtifact{Conflict: &failure.Reference, ConflictEvidence: &normalized}
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", flow.ArtifactOutput{}, err
	}
	contract, err := flow.DevelopmentContract(flow.DevelopmentPrepare)
	if err != nil {
		return "", flow.ArtifactOutput{}, err
	}
	output := contract.Outputs[0]
	return outcome, flow.ArtifactOutput{Port: output.Name, Type: output.Type, Version: output.Version, Payload: raw, Digest: sha256.Sum256(raw), Sources: sources}, nil
}
