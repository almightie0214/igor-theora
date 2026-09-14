package bridge

import (
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
	"testing"
)

func TestIntegrationConfirmationCommandExactEvidence(t *testing.T) {
	for _, noop := range []bool{false, true} {
		i := flow.IntegrationIntent{Identity: "intent", Reservation: "reservation", Request: flow.ExecutionRequest{Project: "p", RunID: "old-run", Epoch: 1, ClaimToken: "token"}, Candidate: flow.IntegrationCandidateEvidence{IntegrationGitTargetKey: "local", IntegrationBranchRef: "refs/heads/main", Binding: flow.ReviewBinding{Head: "H", Commit: "M", Tree: "tree"}}}
		if noop {
			i.Candidate.Binding.Head = "M"
		}
		e := studio.IntegrationPublishEvidence{Intent: i.Identity, Reservation: i.Reservation, Origin: studio.WorktreeOrigin{Project: "p", RunID: "old-run", Epoch: 1, ClaimToken: "token"}, IntegrationGitTarget: studio.IntegrationGitTarget{RepositoryRefKey: "local", Kind: "local", BranchRef: "refs/heads/main"}, ExpectedHead: i.Candidate.Binding.Head, Commit: "M", Tree: "tree", ObservedHead: "M", Outcome: "ref_confirmed", EffectState: "confirmed", RefConfirmed: true}
		c, err := IntegrationConfirmationCommand("confirm", i, e)
		if err != nil || c.Evidence.RunID != "old-run" || c.Evidence.Binding != i.Candidate.Binding {
			t.Fatal(c, err)
		}
		for _, name := range []string{"ack", "unknown", "flag", "run", "token", "reservation", "target", "ref", "head", "commit", "tree", "observed"} {
			t.Run(name, func(t *testing.T) {
				bad := e
				switch name {
				case "ack":
					bad.Outcome = "update_acknowledged"
				case "unknown":
					bad.EffectState = "unknown"
				case "flag":
					bad.RefConfirmed = false
				case "run":
					bad.Origin.RunID = "new-run"
				case "token":
					bad.Origin.ClaimToken = "new-token"
				case "reservation":
					bad.Reservation = "other"
				case "target":
					bad.IntegrationGitTarget.RepositoryRefKey = "other"
				case "ref":
					bad.IntegrationGitTarget.BranchRef = "refs/heads/other"
				case "head":
					bad.ExpectedHead = "other"
				case "commit":
					bad.Commit = "other"
				case "tree":
					bad.Tree = "other"
				case "observed":
					bad.ObservedHead = "descendant"
				}
				if _, err := IntegrationConfirmationCommand("confirm", i, bad); err == nil {
					t.Fatal("unsafe normalization")
				}
			})
		}
	}
}
