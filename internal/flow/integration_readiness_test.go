package flow

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestIntegrationReadinessRejectsUnboundEvidence(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*IntegrationCandidateEvidence)
	}{
		{"target", func(c *IntegrationCandidateEvidence) { c.IntegrationGitTargetKey = "other-target" }},
		{"missing-target", func(c *IntegrationCandidateEvidence) { c.IntegrationGitTargetKey = "" }},
		{"ref", func(c *IntegrationCandidateEvidence) { c.IntegrationBranchRef = "HEAD" }},
		{"tree", func(c *IntegrationCandidateEvidence) { c.Binding.Tree = strings.Repeat("e", 40) }},
		{"head", func(c *IntegrationCandidateEvidence) { c.Binding.Head = strings.Repeat("e", 40) }},
		{"candidate", func(c *IntegrationCandidateEvidence) { c.Binding.Candidate.Digest[0]++ }},
		{"gate", func(c *IntegrationCandidateEvidence) { c.Binding.Gate.Digest[0]++ }},
		{"prepare", func(c *IntegrationCandidateEvidence) { c.PrepareRun = "other-run" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, c := integrationReviewFixture(t)
			tc.change(c.ReviewIntegration)
			if _, err := r.SettleDevelopment(context.Background(), c, developmentApplication(t, r, c)); err == nil {
				t.Fatal("invalid readiness accepted")
			}
			assertReviewReadinessUnsettled(t, r, c)
		})
	}
}

func assertReviewReadinessUnsettled(t *testing.T, r Root, c SettleCommand) {
	t.Helper()
	review := currentFixtureWork(t, r, ExecutionRequest{Project: c.Project, Goal: "goal-id", Task: "task-id"}, WorkID(DevelopmentReview))
	publish := currentFixtureWork(t, r, ExecutionRequest{Project: c.Project, Goal: "goal-id", Task: "task-id"}, WorkID(DevelopmentPublish))
	s, err := r.QueryRuntime(context.Background(), c.Project, "goal-id")
	if err != nil || s.Units[review].RunState != "observed" || s.Snapshot.Units[review].State != WorkRunning || s.Snapshot.Units[publish].State != WorkParked || s.Tasks["downstream"] != TaskPending {
		t.Fatal(s, err)
	}
	digest := commandDigest("result", canonicalResult(c))
	var observations int
	if err := r.store.db.QueryRow("SELECT count(*) FROM flow_execution_observations WHERE project=? AND run_id=? AND result_digest=?", c.Project, c.RunID, digest[:]).Scan(&observations); err != nil || observations != 1 {
		t.Fatal("candidate observation missing or changed", observations, err)
	}
	var count int
	if err := r.store.db.QueryRow("SELECT count(*) FROM flow_receipts WHERE command_id=?", "development-ready-"+c.RunID).Scan(&count); err != nil || count != 0 {
		t.Fatal("partial readiness receipt", count, err)
	}
}

func assertReadinessCandidateSealed(t *testing.T, r Root, q ExecutionRequest, candidate IntegrationCandidateEvidence) {
	t.Helper()
	for _, change := range []func(*IntegrationCandidateEvidence){
		func(e *IntegrationCandidateEvidence) { e.IntegrationBranchRef = "refs/heads/other" },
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
	r, c := integrationReviewFixture(t)
	ctx := context.Background()
	a := developmentApplication(t, r, c)
	first, err := r.SettleDevelopment(ctx, c, a)
	if err != nil || first.Readiness == nil {
		t.Fatal(first, err)
	}
	before := developmentCounts(t, r)
	r = reopenDevelopmentDatabase(t, r)
	replay, err := r.SettleDevelopment(ctx, c, DevelopmentExpansionApplication{})
	if err != nil || !reflect.DeepEqual(first, replay) || !reflect.DeepEqual(before, developmentCounts(t, r)) {
		t.Fatal("replay before runtime initialization", replay, err)
	}
	changed := c
	evidence := *c.ReviewIntegration
	evidence.IntegrationBranchRef = "refs/heads/other"
	changed.ReviewIntegration = &evidence
	if _, err := r.SettleDevelopment(ctx, changed, a); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatal("replay changed candidate", err)
	}
	if err := r.Initialize(ctx, RuntimePolicy{}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, c.Project)
	claim, err := r.Claim(ctx, ClaimCommand{Project: "p", Goal: "goal-id", CommandID: "publish-claim"})
	if err != nil || claim.Request == nil || claim.Request.WorkUnit != first.Readiness.Command.WorkUnit {
		t.Fatal(claim, err)
	}
	q := *claim.Request
	assertReadinessCandidateSealed(t, r, q, *c.ReviewIntegration)
	c.CommandID = "different-result-command"
	if receipt, err := r.SettleDevelopment(ctx, c, a); err != nil || !reflect.DeepEqual(first, receipt) {
		t.Fatal("accepted result replay", receipt, err)
	}
	admission, err := r.AdmitIntegration(ctx, AdmitIntegrationCommand{CommandID: "intent", Request: q, Candidate: *c.ReviewIntegration})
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
