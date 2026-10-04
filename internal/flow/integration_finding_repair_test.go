package flow

import (
	"context"
	"crypto/sha256"
	"testing"
)

func integrationFindingFixture(t *testing.T, stage DevelopmentStage) (Root, SettleCommand) {
	t.Helper()
	r := integrationRoot(t)
	b := integrationBundle("p", "repo/main", 0)
	integrationReadyBundle(t, r, b)
	for _, current := range []DevelopmentStage{DevelopmentPrepare, DevelopmentGate, DevelopmentReview} {
		claim, err := r.Claim(context.Background(), ClaimCommand{Project: "p", Goal: "goal-id", CommandID: string(current)})
		if err != nil || claim.Request == nil {
			t.Fatal(claim, err)
		}
		outcome := map[DevelopmentStage]DevelopmentOutcome{DevelopmentPrepare: DevelopmentClean, DevelopmentGate: DevelopmentGatePassed, DevelopmentReview: DevelopmentChangesRequested}[current]
		if current == stage && current == DevelopmentGate {
			outcome = DevelopmentGateViolation
		}
		result := developmentStageResult(*claim.Request, current, outcome, "result-"+string(current))
		if outcome == DevelopmentGateViolation {
			result.Outputs[0].Payload = reviewFixtureGatePayload("hard_violation")
			result.Outputs[0].Digest = sha256.Sum256(result.Outputs[0].Payload)
		}
		joinExecutionFixture(t, r, result.Project, result.RunID)
		if current == stage {
			return r, result
		}
		if _, err := r.SettleDevelopment(context.Background(), result, developmentApplication(t, r, result)); err != nil {
			t.Fatal(err)
		}
	}
	t.Fatal("missing finding stage")
	return Root{}, SettleCommand{}
}

func TestIntegrationFindingRepairReleasesAndRequeues(t *testing.T) {
	for _, stage := range []DevelopmentStage{DevelopmentGate, DevelopmentReview} {
		t.Run(string(stage), func(t *testing.T) {
			r, result := integrationFindingFixture(t, stage)
			integrationReady(t, r, "sibling", "repo/main", 0)
			first := settleCorrectionAssignment(t, r, result)
			r = reopenDevelopmentDatabase(t, r)
			replay, err := r.SettleDevelopmentResult(context.Background(), result, "")
			if err != nil || replay.Expansion == nil || replay.Expansion.Triage == "" {
				t.Fatal(replay, err)
			}
			if err := r.Initialize(context.Background(), RuntimePolicy{}); err != nil {
				t.Fatal(err)
			}
			finishFindingFix(t, r, *first.Expansion)
			sibling, err := r.Claim(context.Background(), ClaimCommand{Project: "sibling", Goal: "goal-id", CommandID: "sibling-prepare"})
			if err != nil || sibling.Request == nil {
				t.Fatalf("settled finding strands independent target waiter: %+v %v", sibling, err)
			}
			parkAndReleasePrepare(t, r, *sibling.Request, "sibling-park")
			next, err := r.Claim(context.Background(), ClaimCommand{Project: "p", Goal: "goal-id", CommandID: "fresh-prepare"})
			if err != nil || next.Request == nil || next.Request.WorkUnit != first.Expansion.AddUnits[2].ID || next.Request.Integration.Round != 2 {
				t.Fatalf("repaired Prepare cannot acquire fresh reservation: %+v %v", next, err)
			}
		})
	}
}

func finishFindingFix(t *testing.T, r Root, p DevelopmentExpansionPlan) {
	t.Helper()
	claim, err := r.Claim(context.Background(), ClaimCommand{Project: "p", Goal: "goal-id", CommandID: "fix"})
	if err != nil || claim.Request == nil || claim.Request.WorkUnit != p.AddUnits[0].ID {
		t.Fatal(claim, err)
	}
	result := developmentStageResult(*claim.Request, DevelopmentFix, DevelopmentSubmitted, "fixed")
	material, err := r.ReadClaimMaterial(t.Context(), *claim.Request)
	if err != nil {
		t.Fatal(err)
	}
	assignment, err := DecodeFixAssignment(material.Inputs["assignment"].Payload)
	if err != nil {
		t.Fatal(err)
	}
	if assignment.Review != nil {
		bindWorkflowFixEvidence(t, r, *claim.Request, &result)
	}
	joinExecutionFixture(t, r, result.Project, result.RunID)
	if _, err := r.SettleDevelopment(context.Background(), result, developmentApplication(t, r, result)); err != nil {
		t.Fatal(err)
	}
	finalizer, err := r.Claim(context.Background(), ClaimCommand{Project: "p", Goal: "goal-id", CommandID: "finalize-fix"})
	if err != nil || finalizer.Request == nil || finalizer.Request.WorkUnit != p.AddUnits[1].ID {
		t.Fatal(finalizer, err)
	}
	finalized := developmentStageResult(*finalizer.Request, DevelopmentFinalize, DevelopmentFinalized, "finalized")
	joinExecutionFixture(t, r, finalized.Project, finalized.RunID)
	if _, err := r.SettleDevelopment(context.Background(), finalized, developmentApplication(t, r, finalized)); err != nil {
		t.Fatal(err)
	}
}

func parkAndReleasePrepare(t *testing.T, r Root, q ExecutionRequest, id string) ReenterIntegrationCommand {
	t.Helper()
	result := successResult(q)
	result.CommandID, result.ResultID, result.Class = id, id, "budget_exhausted"
	result.Outcome, result.Outputs, result.BudgetEvidence = "", nil, "spent-budget"
	joinExecutionFixture(t, r, q.Project, q.RunID)
	if _, err := r.Settle(context.Background(), result); err != nil {
		t.Fatal(err)
	}
	b, err := r.QueryBundle(context.Background(), q.Project, q.Goal, 0)
	if err != nil {
		t.Fatal(err)
	}
	revision := lineageTask(b, q.Task).Workflow.WorkflowRun
	out, err := r.SettleIntegrationReservation(context.Background(), SettleIntegrationReservationCommand{Project: q.Project, CommandID: id + "-release", Reservation: q.Integration.Identity, SourceRun: q.RunID, ExpectedWorkflowRun: revision})
	if err != nil || !out.Released {
		t.Fatal(out, err)
	}
	return ReenterIntegrationCommand{Project: q.Project, CommandID: id + "-reenter", Reservation: q.Integration.Identity, SourceRun: q.RunID, ExpectedWorkflowRun: revision, BudgetReference: "approved-more"}
}
