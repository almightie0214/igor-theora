package bridge

import (
	"context"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestReconcileIntentPreservesOriginalRunWithoutAdmission(t *testing.T) {
	q := flow.ExecutionRequest{Project: "p", Goal: "g", Task: "t", Node: "publish", RunID: "old-run", Epoch: 1, ClaimToken: "old-token", Integration: &flow.IntegrationEntry{Identity: "reservation", Target: "remote-key", Reserved: true}}
	i := flow.IntegrationIntent{Identity: "intent", Reservation: "reservation", State: "unknown", Request: q, Candidate: flow.IntegrationCandidateEvidence{Target: "remote-key", TargetRef: "refs/heads/main"}}
	target := studio.IntegrationGitTarget{Key: "remote-key", Kind: "remote", Ref: "refs/heads/main"}
	out, err := ReconcileIntegrationIntent(context.Background(), i, target)
	if err == nil || out.Intent != i.Identity || out.Origin.RunID != q.RunID || out.Origin.ClaimToken != q.ClaimToken || out.RefConfirmed || out.EffectState != "unknown" || out.Outcome != "parked" {
		t.Fatalf("%+v %v", out, err)
	}
	for _, kind := range []string{"state", "reservation", "target", "ref", "entry"} {
		t.Run(kind, func(t *testing.T) {
			bad := i
			switch kind {
			case "state":
				bad.State = "settled"
			case "reservation":
				bad.Reservation = "foreign"
			case "target":
				bad.Candidate.Target = "foreign"
			case "ref":
				bad.Candidate.TargetRef = "refs/heads/foreign"
			case "entry":
				bad.Request.Integration = nil
			}
			out, err := ReconcileIntegrationIntent(context.Background(), bad, target)
			if err != flow.ErrStaleRun || out.Intent != "" {
				t.Fatalf("%+v %v", out, err)
			}
		})
	}
}
