package flow

import (
	"context"
	"crypto/sha256"
	"fmt"
	"testing"
)

func TestDevelopmentSettlementContinuesBeyondFifteenCorrections(t *testing.T) {
	b := developmentSettlementBundle()
	downstream := validBundle().Tasks[0]
	downstream.ID, downstream.Key = "downstream", "downstream"
	downstream.Workflow.WorkflowRun = "downstream-graph"
	b.Tasks = append(b.Tasks, downstream)
	b.Edges = []TaskEdge{{From: b.Tasks[0].ID, To: downstream.ID, Kind: RequiresSuccess}}
	r, c := startDevelopmentSettlement(t, b)
	for correction := 1; correction <= 16; correction++ {
		c = runDevelopmentCorrection(t, r, c, b.ID, correction)
	}
	ctx := context.Background()
	current, err := r.QueryBundle(ctx, b.Project, b.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, binding := range lineageTask(current, "task-id").Workflow.Development.Units {
		found = found || binding.Round == 17
	}
	if !found {
		t.Fatal("round 17 lineage missing")
	}
	var state string
	if err := r.store.db.QueryRow("SELECT state FROM flow_tasks WHERE id='task-id'").Scan(&state); err != nil || state != "active" {
		t.Fatalf("correction task: %s %v", state, err)
	}
	if err := r.store.db.QueryRow("SELECT state FROM flow_tasks WHERE id='downstream'").Scan(&state); err != nil || state != "pending" {
		t.Fatalf("downstream: %s %v", state, err)
	}
}

func runDevelopmentCorrection(t *testing.T, r Root, source SettleCommand, goal GoalID, correction int) SettleCommand {
	t.Helper()
	receipt := settleCorrectionAssignment(t, r, source)
	if receipt.Expansion.AddUnits[0].Round != uint32(correction+1) {
		t.Fatalf("correction %d round: %+v", correction, receipt.Expansion)
	}
	stages := []DevelopmentStage{DevelopmentFix, DevelopmentFinalize, DevelopmentPrepare, DevelopmentGate, DevelopmentReview}
	outcomes := []DevelopmentOutcome{DevelopmentSubmitted, DevelopmentFinalized, DevelopmentClean, DevelopmentGatePassed, DevelopmentChangesRequested}
	for i, stage := range stages {
		id := fmt.Sprintf("correction-%d-%s", correction, stage)
		claim, err := r.Claim(t.Context(), ClaimCommand{Project: source.Project, Goal: goal, CommandID: id + "-claim"})
		if err != nil || claim.Request == nil || claim.Request.WorkUnit != receipt.Expansion.AddUnits[i].ID {
			t.Fatalf("%s claim: %+v %v", id, claim, err)
		}
		source = developmentStageResult(*claim.Request, stage, outcomes[i], id+"-result")
		if stage == DevelopmentFix {
			bindWorkflowFixEvidence(t, r, *claim.Request, &source)
		}
		joinExecutionFixture(t, r, source.Project, source.RunID)
		if _, err := r.SettleDevelopment(t.Context(), source, developmentApplication(t, r, source)); err != nil {
			t.Fatalf("%s settle: %v", id, err)
		}
	}
	return source
}

func developmentStageResult(q ExecutionRequest, stage DevelopmentStage, outcome DevelopmentOutcome, id string) SettleCommand {
	c := successResult(q)
	binding := reviewFixtureBinding()
	c.Completion = &CompletionEvidence{Commit: binding.Commit, Tree: binding.Tree, Evidence: []string{binding.Candidate.Object}}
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
