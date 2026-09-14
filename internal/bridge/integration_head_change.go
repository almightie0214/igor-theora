package bridge

import (
	"crypto/sha256"
	"encoding/json"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// IntegrationHeadChangeArtifact normalizes the original Studio dispatch response
// for Flow.SettleDevelopment. Query/reconciliation observations never establish
// NotStarted. The caller retains errors/evidence; this does not perform Git I/O.
func IntegrationHeadChangeArtifact(i flow.IntegrationIntent, e studio.IntegrationPublishEvidence) (flow.ArtifactOutput, error) {
	q, b := i.Request, i.Candidate.Binding
	origin := studio.WorktreeOrigin{Project: string(q.Project), Goal: string(q.Goal), Task: string(q.Task), Node: string(q.Node), RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}
	if e.Outcome != "head_changed" || e.EffectState != "not_started" || e.RefConfirmed {
		return flow.ArtifactOutput{}, flow.ErrIntegrationReconciliationRequired
	}
	if e.Intent != i.Identity || e.Reservation != i.Reservation || e.Origin != origin {
		return flow.ArtifactOutput{}, flow.ErrStaleRun
	}
	if e.IntegrationGitTarget.RepositoryRefKey != i.Candidate.IntegrationGitTargetKey || e.IntegrationGitTarget.BranchRef != i.Candidate.IntegrationBranchRef || e.ExpectedHead != b.Head || e.Commit != b.Commit || e.Tree != b.Tree {
		return flow.ArtifactOutput{}, flow.ErrInvalidResult
	}
	payload, err := json.Marshal(flow.IntegrationHeadChangeEvidence{Intent: i.Identity, Reservation: i.Reservation, Binding: b, IntegrationGitTargetKey: i.Candidate.IntegrationGitTargetKey, IntegrationBranchRef: i.Candidate.IntegrationBranchRef, ObservedHead: e.ObservedHead, NotStarted: true})
	if err != nil {
		return flow.ArtifactOutput{}, err
	}
	return flow.ArtifactOutput{Port: "publication", Type: "flow.development.publication_result", Version: 1, Payload: payload, Digest: sha256.Sum256(payload)}, nil
}
