package flow

import (
	"context"
	"crypto/sha256"
	"fmt"
	"testing"
	"time"
)

func TestDevelopmentSettlementRoundsAndDownstreamFence(t *testing.T) {
	b := developmentSettlementBundle()
	b.Tasks[0].Graph.Development.Policy.MaxRounds = 2
	downstream := validBundle().Tasks[0]
	downstream.ID, downstream.Key = "downstream", "downstream"
	downstream.Graph.Revision.ID = "downstream-graph"
	b.Tasks = append(b.Tasks, downstream)
	b.Edges = []TaskEdge{{From: b.Tasks[0].ID, To: downstream.ID, Kind: RequiresSuccess}}
	r, c := startDevelopmentSettlement(t, b)
	ctx := context.Background()
	first, err := r.SettleDevelopment(ctx, c, developmentApplication(t, r, c))
	if err != nil {
		t.Fatal(err)
	}
	stages := []DevelopmentStage{DevelopmentFix, DevelopmentFinalize, DevelopmentPrepare, DevelopmentGate, DevelopmentReview}
	outcomes := []DevelopmentOutcome{DevelopmentSubmitted, DevelopmentFinalized, DevelopmentClean, DevelopmentGatePassed, DevelopmentChangesRequested}
	for i, stage := range stages {
		claim, err := r.Claim(ctx, ClaimCommand{Project: c.Project, Goal: b.ID, CommandID: fmt.Sprintf("round-claim-%d", i)})
		if err != nil || claim.Request == nil || claim.Request.Node != first.Expansion.AddNodes[i].ID {
			t.Fatalf("%s claim: %+v %v", stage, claim, err)
		}
		result := developmentStageResult(*claim.Request, stage, outcomes[i], fmt.Sprintf("round-result-%d", i))
		receipt, err := r.SettleDevelopment(ctx, result, developmentApplication(t, r, result))
		if err != nil {
			t.Fatalf("%s settle: %v", stage, err)
		}
		if i == 4 && (receipt.Expansion.ParkReason != "round_exhausted" || len(receipt.Expansion.AddNodes) != 0) {
			t.Fatalf("exhaustion: %+v", receipt)
		}
	}
	assertDevelopmentExhaustion(t, r, b)
}

func assertDevelopmentExhaustion(t *testing.T, r Root, b GoalBundle) {
	t.Helper()
	ctx := context.Background()
	r = reopenDevelopmentDatabase(t, r)
	if err := r.Initialize(ctx, RuntimePolicy{Capacity: 1, LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	claim, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "after-exhaustion"})
	if err != nil || claim.Request != nil {
		t.Fatalf("early downstream/publish: %+v %v", claim, err)
	}
	var state string
	if err := r.store.db.QueryRow("SELECT state FROM flow_tasks WHERE id='task-id'").Scan(&state); err != nil || state != "parked" {
		t.Fatalf("exhaustion task: %s %v", state, err)
	}
	if err := r.store.db.QueryRow("SELECT state FROM flow_tasks WHERE id='downstream'").Scan(&state); err != nil || state != "pending" {
		t.Fatalf("downstream: %s %v", state, err)
	}
}

func developmentStageResult(q ExecutionRequest, stage DevelopmentStage, outcome DevelopmentOutcome, id string) SettleCommand {
	c := successResult(q)
	c.CommandID, c.ResultID, c.Outcome = id, id, string(outcome)
	contract, _ := DevelopmentContract(stage)
	c.Outputs = nil
	for _, port := range contract.Outputs {
		payload := reviewFixturePayload(port.Name)
		c.Outputs = append(c.Outputs, ArtifactOutput{Port: port.Name, Type: port.Type, Payload: payload, Digest: sha256.Sum256(payload)})
	}
	if stage == DevelopmentReview {
		setReviewFixtureVerdict(&c)
		if outcome == DevelopmentReviewPassed {
			c.ReviewIntegration = reviewIntegrationFixture(q, reviewFixtureBinding())
		}
	}
	return c
}

func reviewIntegrationFixture(q ExecutionRequest, binding ReviewBinding) *IntegrationCandidateEvidence {
	if q.Integration == nil {
		return nil
	}
	return &IntegrationCandidateEvidence{Binding: binding, IntegrationGitTargetKey: q.Integration.IntegrationGitTargetKey, IntegrationBranchRef: "refs/heads/main", ImplementationCommit: binding.Commit, PrepareRun: q.Inputs["preparation"].ProducerRun}
}
