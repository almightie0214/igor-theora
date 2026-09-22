package flow

import (
	"context"
	"crypto/sha256"
	"reflect"
	"testing"
	"time"
)

func integrationFindingFixture(t *testing.T, stage DevelopmentStage, maxRounds ...uint32) (Root, SettleCommand) {
	t.Helper()
	r := integrationRoot(t)
	b := integrationBundle("p", "repo/main", 0)
	if len(maxRounds) != 0 {
		b.Tasks[0].Graph.Development.Policy.MaxRounds = maxRounds[0]
	}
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
			result.Outputs[0].Payload = reviewFixtureGatePayload("violation")
			result.Outputs[0].Digest = sha256.Sum256(result.Outputs[0].Payload)
		}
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

func TestIntegrationFindingRoundExhaustionReleasesTarget(t *testing.T) {
	for _, stage := range []DevelopmentStage{DevelopmentGate, DevelopmentReview} {
		t.Run(string(stage), func(t *testing.T) {
			r, result := integrationFindingFixture(t, stage, 1)
			app := developmentApplication(t, r, result)
			integrationReady(t, r, "sibling", "repo/main", 0)

			first, err := r.SettleDevelopment(t.Context(), result, app)
			if err != nil || first.Expansion.ParkReason != "round_exhausted" || len(first.Expansion.AddNodes) != 0 {
				t.Fatal(first, err)
			}
			r = reopenDevelopmentDatabase(t, r)
			replay, err := r.SettleDevelopment(t.Context(), result, DevelopmentExpansionApplication{})
			if err != nil || !reflect.DeepEqual(first, replay) {
				t.Fatal(replay, err)
			}
			if err := r.Initialize(t.Context(), RuntimePolicy{Capacity: 8, LeaseDuration: time.Minute}); err != nil {
				t.Fatal(err)
			}
			sibling, err := r.Claim(t.Context(), ClaimCommand{Project: "sibling", Goal: "goal-id", CommandID: "sibling-prepare"})
			if err != nil || sibling.Request == nil {
				t.Fatalf("exhausted finding strands independent target waiter: %+v %v", sibling, err)
			}
			var state string
			if err := r.store.db.QueryRow("SELECT state FROM flow_tasks WHERE project='p' AND id='task-id'").Scan(&state); err != nil || state != "parked" {
				t.Fatal("exhausted task resumed", state, err)
			}
		})
	}
}

func TestIntegrationFindingRepairReleasesAndRequeues(t *testing.T) {
	for _, stage := range []DevelopmentStage{DevelopmentGate, DevelopmentReview} {
		t.Run(string(stage), func(t *testing.T) {
			r, result := integrationFindingFixture(t, stage)
			app := developmentApplication(t, r, result)
			integrationReady(t, r, "sibling", "repo/main", 0)
			first, err := r.SettleDevelopment(context.Background(), result, app)
			if err != nil {
				t.Fatal(err)
			}
			r = reopenDevelopmentDatabase(t, r)
			replay, err := r.SettleDevelopment(context.Background(), result, DevelopmentExpansionApplication{})
			if err != nil || !reflect.DeepEqual(first, replay) {
				t.Fatal(replay, err)
			}
			if err := r.Initialize(context.Background(), RuntimePolicy{Capacity: 8, LeaseDuration: time.Minute}); err != nil {
				t.Fatal(err)
			}
			finishFindingFix(t, r, app.Plan)
			sibling, err := r.Claim(context.Background(), ClaimCommand{Project: "sibling", Goal: "goal-id", CommandID: "sibling-prepare"})
			if err != nil || sibling.Request == nil {
				t.Fatalf("settled finding strands independent target waiter: %+v %v", sibling, err)
			}
			parkAndReleasePrepare(t, r, *sibling.Request, "sibling-park")
			next, err := r.Claim(context.Background(), ClaimCommand{Project: "p", Goal: "goal-id", CommandID: "fresh-prepare"})
			if err != nil || next.Request == nil || next.Request.Node != app.Plan.AddNodes[2].ID || next.Request.Integration.Round != 2 {
				t.Fatalf("repaired Prepare cannot acquire fresh reservation: %+v %v", next, err)
			}
		})
	}
}

func finishFindingFix(t *testing.T, r Root, p DevelopmentExpansionPlan) {
	t.Helper()
	claim, err := r.Claim(context.Background(), ClaimCommand{Project: "p", Goal: "goal-id", CommandID: "fix"})
	if err != nil || claim.Request == nil || claim.Request.Node != p.AddNodes[0].ID {
		t.Fatal(claim, err)
	}
	result := developmentStageResult(*claim.Request, DevelopmentFix, DevelopmentSubmitted, "fixed")
	if _, err := r.SettleDevelopment(context.Background(), result, developmentApplication(t, r, result)); err != nil {
		t.Fatal(err)
	}
	finalizer, err := r.Claim(context.Background(), ClaimCommand{Project: "p", Goal: "goal-id", CommandID: "finalize-fix"})
	if err != nil || finalizer.Request == nil || finalizer.Request.Node != p.AddNodes[1].ID {
		t.Fatal(finalizer, err)
	}
	finalized := developmentStageResult(*finalizer.Request, DevelopmentFinalize, DevelopmentFinalized, "finalized")
	if _, err := r.SettleDevelopment(context.Background(), finalized, developmentApplication(t, r, finalized)); err != nil {
		t.Fatal(err)
	}
}

func parkAndReleasePrepare(t *testing.T, r Root, q ExecutionRequest, id string) ReenterIntegrationCommand {
	t.Helper()
	result := successResult(q)
	result.CommandID, result.ResultID, result.Class = id, id, "budget_exhausted"
	result.Outcome, result.Outputs, result.BudgetEvidence = "", nil, "spent-budget"
	if _, err := r.Settle(context.Background(), result); err != nil {
		t.Fatal(err)
	}
	b, err := r.QueryBundle(context.Background(), q.Project, q.Goal, 0)
	if err != nil {
		t.Fatal(err)
	}
	revision := lineageTask(b, q.Task).Graph.Revision
	out, err := r.SettleIntegrationReservation(context.Background(), SettleIntegrationReservationCommand{Project: q.Project, CommandID: id + "-release", Reservation: q.Integration.Identity, SourceRun: q.RunID, ExpectedRevision: revision})
	if err != nil || !out.Released {
		t.Fatal(out, err)
	}
	return ReenterIntegrationCommand{Project: q.Project, CommandID: id + "-reenter", Reservation: q.Integration.Identity, SourceRun: q.RunID, ExpectedRevision: revision, BudgetReference: "approved-more", MaxRounds: 5}
}
