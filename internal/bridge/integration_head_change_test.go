package bridge

import (
	"crypto/sha256"
	"encoding/json"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestIntegrationHeadChangeArtifactKeepsOriginalEvidence(t *testing.T) {
	i := flow.IntegrationIntent{Identity: "intent", Reservation: "reservation", Request: flow.ExecutionRequest{Project: "p", RunID: "run"}, Candidate: flow.IntegrationCandidateEvidence{IntegrationGitTargetKey: "local", IntegrationBranchRef: "refs/heads/main", Binding: flow.ReviewBinding{Head: "H", Commit: "M", Tree: "tree"}}}
	e := studio.IntegrationPublishEvidence{Intent: i.Identity, Reservation: i.Reservation, Origin: studio.WorktreeOrigin{Project: "p", RunID: "run"}, IntegrationGitTarget: studio.IntegrationGitTarget{RepositoryRefKey: "local", BranchRef: "refs/heads/main"}, ExpectedHead: "H", Commit: "M", Tree: "tree", ObservedHead: "new H", Outcome: "head_changed", EffectState: "not_started"}
	a, err := IntegrationHeadChangeArtifact(i, e)
	if err != nil || a.Digest != sha256.Sum256(a.Payload) {
		t.Fatal(a, err)
	}
	var payload flow.IntegrationHeadChangeEvidence
	if err = json.Unmarshal(a.Payload, &payload); err != nil || !payload.NotStarted || payload.Binding != i.Candidate.Binding || payload.ObservedHead != e.ObservedHead {
		t.Fatal(payload, err)
	}
	for _, name := range []string{"unknown", "confirmed", "late-run", "target", "tree"} {
		t.Run(name, func(t *testing.T) {
			bad := e
			switch name {
			case "unknown":
				bad.EffectState = "unknown"
			case "confirmed":
				bad.RefConfirmed = true
			case "late-run":
				bad.Origin.RunID = "other"
			case "target":
				bad.IntegrationGitTarget.RepositoryRefKey = "other"
			case "tree":
				bad.Tree = "other"
			}
			if _, err := IntegrationHeadChangeArtifact(i, bad); err == nil {
				t.Fatal("unsafe normalization")
			}
		})
	}
}
