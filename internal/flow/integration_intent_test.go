package flow

import (
	"context"
	"crypto/sha256"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// Publish remains disabled in production until the Git executor/ref verifier is
// wired. Only this fixture opens the parked leaf after real stage settlement.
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
	ctx := context.Background()
	r := integrationRoot(t)
	b := integrationBundle("p", "repo/main", 0)
	b.Tasks[0].Graph.Development.Policy.MaxRounds = rounds
	downstream := validBundle().Tasks[0]
	downstream.ID, downstream.Key, downstream.Graph.Revision.ID = "downstream", "downstream", "downstream-graph"
	b.Tasks = append(b.Tasks, downstream)
	b.Edges = []TaskEdge{{From: b.Tasks[0].ID, To: downstream.ID, Kind: RequiresSuccess}}
	integrationReadyBundle(t, r, b)
	for i, stage := range []DevelopmentStage{DevelopmentPrepare, DevelopmentGate, DevelopmentReview} {
		claim, err := r.Claim(ctx, ClaimCommand{Project: "p", Goal: "goal-id", CommandID: string(stage)})
		if err != nil || claim.Request == nil {
			t.Fatal(claim, err)
		}
		outcomes := []DevelopmentOutcome{DevelopmentClean, DevelopmentGatePassed, DevelopmentReviewPassed}
		c := developmentStageResult(*claim.Request, stage, outcomes[i], "result-"+string(stage))
		switch stage {
		case DevelopmentPrepare:
			c.Outputs[0].Payload = canonicalJSON(struct{ Candidate ReviewCandidateReference }{binding.Candidate})
		case DevelopmentGate:
			c.Outputs[0].Payload = canonicalJSON(ReviewGateEvidence{Binding: binding, Outcome: "pass"})
		case DevelopmentReview:
			c.Outputs[0].Payload = canonicalJSON(ReviewVerdict{Version: 1, Binding: binding, Verdict: DevelopmentReviewPassed, Findings: []ReviewFinding{}})
		}
		c.Outputs[0].Digest = sha256.Sum256(c.Outputs[0].Payload)
		if _, err := r.SettleDevelopment(ctx, c, developmentApplication(t, r, c)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.store.db.Exec("UPDATE flow_tasks SET state='active' WHERE project='p' AND id='task-id'"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.store.db.Exec("UPDATE flow_nodes SET state='pending' WHERE project='p' AND id=?", DevelopmentPublish); err != nil {
		t.Fatal(err)
	}
	claim, err := r.Claim(ctx, ClaimCommand{Project: "p", Goal: "goal-id", CommandID: "publish-claim"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	q := *claim.Request
	return r, AdmitIntegrationCommand{CommandID: "intent", Request: q, Candidate: IntegrationCandidateEvidence{
		Binding: binding, Target: "repo/main", TargetRef: "refs/heads/main",
		ImplementationCommit: strings.Repeat("d", 40), PrepareRun: q.Inputs["preparation"].ProducerRun,
	}}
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
