package flow

import (
	"context"
	"crypto/sha256"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// The fixture uses owner readiness after accepted stage settlement. It never
// grants publication authority by editing lifecycle projections.
func integrationPublishFixture(t *testing.T) (Root, AdmitIntegrationCommand) {
	t.Helper()
	return integrationPublishRoundsFixture(t, 3)
}

func integrationPublishRoundsFixture(t *testing.T, rounds uint32) (Root, AdmitIntegrationCommand) {
	t.Helper()
	return integrationPublishBindingFixture(t, rounds, reviewFixtureBinding())
}

func integrationPublishBindingFixture(t *testing.T, rounds uint32, binding ReviewBinding) (Root, AdmitIntegrationCommand) {
	t.Helper()
	r, ready := integrationReadinessFixture(t, rounds, binding)
	ctx := context.Background()
	claim, err := r.Claim(ctx, ClaimCommand{Project: "p", Goal: "goal-id", CommandID: "publish-claim"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	return r, AdmitIntegrationCommand{CommandID: "intent", Request: *claim.Request, Candidate: ready.Candidate}
}

func integrationReadinessFixture(t *testing.T, rounds uint32, binding ReviewBinding) (Root, ReadyIntegrationCommand) {
	t.Helper()
	r := integrationRoot(t)
	b := integrationBundle("p", "repo/main", 0)
	b.Tasks[0].Graph.Development.Policy.MaxRounds = rounds
	return integrationReadinessBundleFixture(t, r, b, binding)
}

func integrationReadinessBundleFixture(t *testing.T, r Root, b GoalBundle, binding ReviewBinding) (Root, ReadyIntegrationCommand) {
	t.Helper()
	r, c := integrationReviewBundleFixture(t, r, b, binding)
	receipt, err := r.SettleDevelopment(context.Background(), c, developmentApplication(t, r, c))
	if err != nil || receipt.Readiness == nil {
		t.Fatal(receipt, err)
	}
	return r, receipt.Readiness.Command
}

func integrationReviewFixture(t *testing.T) (Root, SettleCommand) {
	t.Helper()
	return integrationReviewBundleFixture(t, integrationRoot(t), integrationBundle("p", "repo/main", 0), reviewFixtureBinding())
}

func integrationReviewBundleFixture(t *testing.T, r Root, b GoalBundle, binding ReviewBinding) (Root, SettleCommand) {
	t.Helper()
	ctx := context.Background()
	downstream := validBundle().Tasks[0]
	downstream.ID, downstream.Key, downstream.Graph.Revision.ID = "downstream", "downstream", "downstream-graph"
	b.Tasks = append(b.Tasks, downstream)
	b.Edges = []TaskEdge{{From: b.Tasks[0].ID, To: downstream.ID, Kind: RequiresSuccess}}
	integrationReadyBundle(t, r, b)
	var prepareRun string
	for i, stage := range []DevelopmentStage{DevelopmentPrepare, DevelopmentGate, DevelopmentReview} {
		claim, err := r.Claim(ctx, ClaimCommand{Project: "p", Goal: "goal-id", CommandID: string(stage)})
		if err != nil || claim.Request == nil {
			t.Fatal(claim, err)
		}
		outcomes := []DevelopmentOutcome{DevelopmentClean, DevelopmentGatePassed, DevelopmentReviewPassed}
		c := developmentStageResult(*claim.Request, stage, outcomes[i], "result-"+string(stage))
		switch stage {
		case DevelopmentPrepare:
			prepareRun = claim.Request.RunID
			c.Outputs[0].Payload = canonicalJSON(struct{ Candidate ReviewCandidateReference }{binding.Candidate})
		case DevelopmentGate:
			c.Outputs[0].Payload = canonicalJSON(ReviewGateEvidence{Binding: binding, Outcome: "pass"})
		case DevelopmentReview:
			c.Outputs[0].Payload = canonicalJSON(ReviewVerdict{Version: 1, Binding: binding, Verdict: DevelopmentReviewPassed, Findings: []ReviewFinding{}})
		}
		c.Outputs[0].Digest = sha256.Sum256(c.Outputs[0].Payload)
		if stage == DevelopmentReview {
			c.ReviewIntegration = &IntegrationCandidateEvidence{Binding: binding, IntegrationGitTargetKey: b.Tasks[0].Graph.Development.IntegrationGitTargetKey, IntegrationBranchRef: "refs/heads/main", ImplementationCommit: strings.Repeat("d", 40), PrepareRun: prepareRun}
			return r, c
		}
		if _, err := r.SettleDevelopment(ctx, c, developmentApplication(t, r, c)); err != nil {
			t.Fatal(err)
		}
	}
	t.Fatal("review claim missing")
	return r, SettleCommand{}
}

func TestIntegrationIntentDurableAndReplayCannotMutate(t *testing.T) {
	r, c := integrationPublishFixture(t)
	ctx := context.Background()
	receipt, err := r.AdmitIntegration(ctx, c)
	if err != nil || !receipt.MutationAllowed || receipt.Intent.State != "unknown" {
		t.Fatal(receipt, err)
	}
	if receipt.Intent.Candidate != c.Candidate || receipt.Intent.Reservation != c.Request.Integration.Identity {
		t.Fatal(receipt)
	}
	replay, err := r.AdmitIntegration(ctx, c)
	if err != nil || replay.MutationAllowed || !reflect.DeepEqual(receipt.Intent, replay.Intent) {
		t.Fatal(replay, err)
	}
	r = reopenDevelopmentDatabase(t, r)
	queried, err := r.QueryIntegrationIntent(ctx, c.Request.Project, receipt.Intent.Identity)
	if err != nil || !reflect.DeepEqual(receipt.Intent, queried) {
		t.Fatal(queried, err)
	}
	replay, err = r.AdmitIntegration(ctx, c)
	if err != nil || replay.MutationAllowed {
		t.Fatal(replay, err)
	}
	c.CommandID = "duplicate"
	if _, err = r.AdmitIntegration(ctx, c); !errors.Is(err, ErrIntegrationIntentExists) {
		t.Fatal(err)
	}
}

func TestIntegrationIntentRejectsDifferentReviewedTree(t *testing.T) {
	r, c := integrationPublishFixture(t)
	c.Candidate.Binding.Tree = strings.Repeat("e", 40)
	if _, err := r.AdmitIntegration(context.Background(), c); !errors.Is(err, ErrInvalidResult) {
		t.Fatal(err)
	}
	var count int
	if err := r.store.db.QueryRow("SELECT count(*) FROM flow_integration_intents").Scan(&count); err != nil || count != 0 {
		t.Fatal(count, err)
	}
}
