package bridge

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"sort"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// CaptureImplementationArtifact returns trusted executor material for the existing
// Implement/Fix output port. It neither settles a Run nor writes Flow tables;
// dispatch, effect accounting and task completion remain their existing owners.
// The approved repository is resolved from project configuration on consumption,
// not from an agent-controlled path in the reference payload.
func CaptureImplementationArtifact(ctx context.Context, q flow.ExecutionRequest, c studio.ImplementationCommand, port studio.WorktreeLeasePort) (flow.ArtifactOutput, error) {
	expected := studio.WorktreeOrigin{Project: string(q.Project), Goal: string(q.Goal), Task: string(q.Task), Node: string(q.Node), RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}
	if c.Worktree.Origin != expected {
		return flow.ArtifactOutput{}, studio.ErrConflict
	}
	sources := []string{}
	seen := map[string]bool{}
	for _, input := range q.Inputs {
		if input.Project != q.Project || input.ID == "" {
			return flow.ArtifactOutput{}, studio.ErrConflict
		}
		if !seen[input.ID] {
			sources = append(sources, input.ID)
			seen[input.ID] = true
		}
	}
	sort.Strings(sources)
	ref, err := studio.CaptureImplementation(ctx, c, port)
	if err != nil {
		return flow.ArtifactOutput{}, err
	}
	raw, err := json.Marshal(ref)
	if err != nil {
		return flow.ArtifactOutput{}, err
	}
	contract, err := flow.DevelopmentContract(flow.DevelopmentImplement)
	if err != nil {
		return flow.ArtifactOutput{}, err
	}
	output := contract.Outputs[0]
	return flow.ArtifactOutput{Port: output.Name, Type: output.Type, Version: output.Version, Payload: raw, Digest: sha256.Sum256(raw), Sources: sources}, nil
}
