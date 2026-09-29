package bridge

import (
	"context"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestPublishAdmissionConsumedBeforeGitAndNeverReplayed(t *testing.T) {
	q := flow.ExecutionRequest{Project: "p", Goal: "g", Task: "t", WorkUnit: "publish", RunID: "publish-run", Epoch: 1, ClaimToken: "token", Integration: &flow.IntegrationEntry{Identity: "reservation", IntegrationGitTargetKey: "physical-key", Reserved: true}}
	admission := flow.IntegrationAdmission{MutationAllowed: true, Intent: flow.IntegrationIntent{Identity: "intent", Reservation: "reservation", State: "unknown", Request: q, Candidate: flow.IntegrationCandidateEvidence{IntegrationGitTargetKey: "physical-key", IntegrationBranchRef: "refs/heads/main"}}}
	// An unsupported transport reaches Studio but cannot execute Git. Identity is
	// preserved on failure and the consumed response cannot grant a second attempt.
	target := studio.IntegrationGitTarget{RepositoryRefKey: "physical-key", Kind: "remote", BranchRef: "refs/heads/main"}
	out, err := PublishAdmittedIntegration(context.Background(), &admission, "", target, func(context.Context) error { return nil })
	if err == nil || out.Intent != "intent" || out.Origin.RunID != q.RunID || out.EffectState != "not_started" || admission.MutationAllowed {
		t.Fatalf("%+v %+v %v", admission, out, err)
	}
	out, err = PublishAdmittedIntegration(context.Background(), &admission, "", target, func(context.Context) error { return nil })
	if err == nil || out.Intent != "" {
		t.Fatalf("replayed admission reached executor: %+v %v", out, err)
	}
}

func TestPublishAdmissionRejectsReservationMismatch(t *testing.T) {
	for _, kind := range []string{"state", "reservation", "target", "ref", "unreserved"} {
		t.Run(kind, func(t *testing.T) {
			entry := &flow.IntegrationEntry{Identity: "reservation", IntegrationGitTargetKey: "key", Reserved: true}
			i := flow.IntegrationIntent{Identity: "intent", State: "unknown", Reservation: "reservation", Request: flow.ExecutionRequest{Integration: entry}, Candidate: flow.IntegrationCandidateEvidence{IntegrationGitTargetKey: "key", IntegrationBranchRef: "refs/heads/main"}}
			switch kind {
			case "state":
				i.State = "settled"
			case "reservation":
				i.Reservation = "other"
			case "target":
				i.Candidate.IntegrationGitTargetKey = "other"
			case "ref":
				i.Candidate.IntegrationBranchRef = "refs/heads/other"
			case "unreserved":
				entry.Reserved = false
			}
			a := flow.IntegrationAdmission{Intent: i, MutationAllowed: true}
			out, err := PublishAdmittedIntegration(context.Background(), &a, "", studio.IntegrationGitTarget{RepositoryRefKey: "key", Kind: "local", BranchRef: "refs/heads/main"}, func(context.Context) error { return nil })
			if err != flow.ErrStaleRun || a.MutationAllowed || out.Intent != "" {
				t.Fatalf("%+v %v", out, err)
			}
		})
	}
}
