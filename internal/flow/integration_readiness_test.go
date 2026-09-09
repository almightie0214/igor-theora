package flow

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestIntegrationReadinessRejectsUnboundEvidence(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*ReadyIntegrationCommand)
	}{
		{"task", func(c *ReadyIntegrationCommand) { c.Task = "downstream" }},
		{"node", func(c *ReadyIntegrationCommand) { c.Node = NodeID(DevelopmentReview) }},
		{"revision", func(c *ReadyIntegrationCommand) { c.ExpectedRevision.Revision-- }},
		{"reservation", func(c *ReadyIntegrationCommand) { c.Reservation = "other-round" }},
		{"target", func(c *ReadyIntegrationCommand) { c.Candidate.Target = "other-target" }},
		{"missing-target", func(c *ReadyIntegrationCommand) { c.Candidate.Target = "" }},
		{"tree", func(c *ReadyIntegrationCommand) { c.Candidate.Binding.Tree = strings.Repeat("e", 40) }},
		{"candidate", func(c *ReadyIntegrationCommand) { c.Candidate.Binding.Candidate.Digest[0]++ }},
		{"gate", func(c *ReadyIntegrationCommand) { c.Candidate.Binding.Gate.Digest[0]++ }},
		{"prepare", func(c *ReadyIntegrationCommand) { c.Candidate.PrepareRun = "other-run" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, c := integrationReadinessFixture(t, 3, reviewFixtureBinding())
			tc.change(&c)
			if _, err := r.ReadyIntegration(context.Background(), c); err == nil {
				t.Fatal("invalid readiness accepted")
			}
			assertIntegrationReadinessParked(t, r)
		})
	}
}

func assertIntegrationReadinessParked(t *testing.T, r Root) {
	t.Helper()
	ctx := context.Background()
	s, err := r.QueryRuntime(ctx, "p", "goal-id")
	if err != nil || s.Tasks["task-id"] != TaskParked || s.Tasks["downstream"] != TaskPending {
		t.Fatal(s, err)
	}
	claim, err := r.Claim(ctx, ClaimCommand{Project: "p", Goal: "goal-id", CommandID: "parked-claim"})
	if err != nil || claim.Request != nil {
		t.Fatal(claim, err)
	}
}

func assertReadinessCandidateSealed(t *testing.T, r Root, q ExecutionRequest, candidate IntegrationCandidateEvidence) {
	t.Helper()
	for _, change := range []func(*IntegrationCandidateEvidence){
		func(e *IntegrationCandidateEvidence) { e.TargetRef = "refs/heads/other" },
		func(e *IntegrationCandidateEvidence) { e.ImplementationCommit = strings.Repeat("e", 40) },
	} {
		bad := candidate
		change(&bad)
		if _, err := r.AdmitIntegration(context.Background(), AdmitIntegrationCommand{CommandID: "bad", Request: q, Candidate: bad}); err == nil {
			t.Fatal("candidate changed after readiness")
		}
	}
}

func TestIntegrationReadinessReplayReopenAndCandidateSeal(t *testing.T) {
	r, c := integrationReadinessFixture(t, 3, reviewFixtureBinding())
	ctx := context.Background()
	assertIntegrationReadinessParked(t, r)
	first, err := r.ReadyIntegration(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	r = reopenDevelopmentDatabase(t, r)
	if err := r.Initialize(ctx, RuntimePolicy{Capacity: 8, LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	replay, err := r.ReadyIntegration(ctx, c)
	if err != nil || !reflect.DeepEqual(first, replay) {
		t.Fatal(replay, err)
	}
	claim, err := r.Claim(ctx, ClaimCommand{Project: "p", Goal: "goal-id", CommandID: "publish-claim"})
	if err != nil || claim.Request == nil || claim.Request.Node != c.Node {
		t.Fatal(claim, err)
	}
	q := *claim.Request
	assertReadinessCandidateSealed(t, r, q, c.Candidate)
	if _, err := r.ReadyIntegration(ctx, c); err != nil {
		t.Fatal(err)
	}
	duplicate := c
	duplicate.CommandID = "different-ready"
	if _, err := r.ReadyIntegration(ctx, duplicate); err == nil {
		t.Fatal("running leaf reopened")
	}
	admission, err := r.AdmitIntegration(ctx, AdmitIntegrationCommand{CommandID: "intent", Request: q, Candidate: c.Candidate})
	if err != nil || !admission.MutationAllowed {
		t.Fatal(admission, err)
	}
	assertReadinessPendingConfirmation(t, r)
}

func assertReadinessPendingConfirmation(t *testing.T, r Root) {
	t.Helper()
	ctx := context.Background()
	state, err := r.QueryRuntime(ctx, "p", "goal-id")
	if err != nil || state.Tasks["task-id"] == TaskSucceeded || state.Tasks["downstream"] != TaskPending {
		t.Fatal(state, err)
	}
	claim, err := r.Claim(ctx, ClaimCommand{Project: "p", Goal: "goal-id", CommandID: "before-confirm"})
	if err != nil || claim.Request != nil {
		t.Fatal(claim, err)
	}
}
