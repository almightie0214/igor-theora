package flow

import (
	"context"
	"testing"
)

func TestIntegrationReleaseWaitsForActiveDescendant(t *testing.T) {
	r, c := analysisFixture(t)
	receipt, err := r.RequestConflictAnalysis(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	next, err := r.Claim(context.Background(), ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "analysis-run"})
	if err != nil || next.Request == nil {
		t.Fatal(next, err)
	}
	command := conflictReleaseCommand(t, r)
	command.ExpectedRevision = receipt.Revision
	if _, err := r.SettleIntegrationReservation(context.Background(), command); err == nil {
		t.Fatal("active descendant released")
	}
}

func TestIntegrationReleaseBeforeConflictAnalysis(t *testing.T) {
	r, c := analysisFixture(t)
	out, err := r.SettleIntegrationReservation(context.Background(), conflictReleaseCommand(t, r))
	if err != nil || !out.Released {
		t.Fatal(out, err)
	}
	receipt, err := r.RequestConflictAnalysis(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	integrationReady(t, r, "sibling", "repo:refs/heads/main", 0)
	next, err := r.Claim(context.Background(), ClaimCommand{Project: "sibling", Goal: c.Goal, CommandID: "sibling"})
	if err != nil || next.Request == nil {
		t.Fatal(next, err)
	}
	analysis, err := r.Claim(context.Background(), ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "diagnose"})
	if err != nil || analysis.Request == nil || analysis.Request.Node != receipt.Node {
		t.Fatal(analysis, err)
	}
}

func TestIntegrationReleaseRejectsActiveStaleAndForgedSource(t *testing.T) {
	r, c := conflictFixture(t, false)
	queue, err := r.QueryIntegrationQueue(context.Background(), "repo:refs/heads/main")
	if err != nil {
		t.Fatal(err)
	}
	cmd := SettleIntegrationReservationCommand{Project: c.Project, CommandID: "release", SourceRun: c.RunID, Reservation: queue[0].Identity, ExpectedRevision: GraphRevision{ID: queue[0].Graph, Revision: 1}}
	if _, err := r.SettleIntegrationReservation(context.Background(), cmd); err == nil {
		t.Fatal("active source released")
	}
	settleConflict(t, r, c)
	valid := conflictReleaseCommand(t, r)
	for _, mutate := range []func(*SettleIntegrationReservationCommand){
		func(c *SettleIntegrationReservationCommand) { c.SourceRun = "forged" },
		func(c *SettleIntegrationReservationCommand) { c.ExpectedRevision.Revision++ },
		func(c *SettleIntegrationReservationCommand) { c.Project = "other" },
	} {
		bad := valid
		mutate(&bad)
		if _, err := r.SettleIntegrationReservation(context.Background(), bad); err == nil {
			t.Fatal("invalid source released", bad)
		}
	}
}

func TestIntegrationUnknownIntentNeverReleases(t *testing.T) {
	r, admission := integrationPublishFixture(t)
	if _, err := r.AdmitIntegration(context.Background(), admission); err != nil {
		t.Fatal(err)
	}
	q := admission.Request
	result := successResult(q)
	result.CommandID, result.ResultID = "park-result", "park-result"
	result.Class, result.EffectState, result.Outputs = "parked", "settled", nil
	if _, err := r.Settle(context.Background(), result); err != nil {
		t.Fatal(err)
	}
	c := SettleIntegrationReservationCommand{Project: q.Project, CommandID: "release", SourceRun: q.RunID, Reservation: q.Integration.Identity, ExpectedRevision: q.ExecutionGraph}
	out, err := r.SettleIntegrationReservation(context.Background(), c)
	if err != nil || out.Released || !out.TargetQuarantined {
		t.Fatal(out, err)
	}
}

func TestIntegrationParkedGateRequiresFreshRound(t *testing.T) {
	r, q := integrationPreparedGate(t)
	result := successResult(q)
	result.CommandID, result.ResultID = "budget-result", "budget-result"
	result.Class, result.Outputs = "budget_exhausted", nil
	result.Checkpoint = []byte("checkpoint")
	result.BudgetEvidence = "old-budget"
	if _, err := r.Settle(context.Background(), result); err != nil {
		t.Fatal(err)
	}
	resume := ResumeParkedCommand{Project: q.Project, CommandID: "resume", ExpectedRun: q.RunID, BudgetReference: "new-budget"}
	if _, err := r.ResumeParked(context.Background(), resume); err == nil {
		t.Fatal("stale gate resumed")
	}
	release := SettleIntegrationReservationCommand{Project: q.Project, CommandID: "release", SourceRun: q.RunID, Reservation: q.Integration.Identity, ExpectedRevision: q.ExecutionGraph}
	out, err := r.SettleIntegrationReservation(context.Background(), release)
	if err != nil || !out.Released {
		t.Fatal(out, err)
	}
	c := ReenterIntegrationCommand{Project: q.Project, CommandID: "reenter", Reservation: release.Reservation, SourceRun: q.RunID, ExpectedRevision: q.ExecutionGraph, BudgetReference: "new-budget", MaxRounds: 3}
	receipt, err := r.ReenterIntegration(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	next, err := r.Claim(context.Background(), ClaimCommand{Project: q.Project, Goal: q.Goal, CommandID: "fresh"})
	if err != nil || next.Request == nil || next.Request.Node != receipt.Prepare {
		t.Fatal(next, err)
	}
}

func integrationPreparedGate(t *testing.T) (Root, ExecutionRequest) {
	t.Helper()
	r := integrationRoot(t)
	integrationReady(t, r, "p", "repo/main", 0)
	claim, err := r.Claim(context.Background(), ClaimCommand{Project: "p", Goal: "goal-id", CommandID: "prepare", ReplayClass: ReplaySideEffectFree})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	c := developmentStageResult(*claim.Request, DevelopmentPrepare, DevelopmentClean, "prepared")
	plan, err := r.PlanDevelopment(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.SettleDevelopment(context.Background(), c, DevelopmentExpansionApplication{Plan: plan}); err != nil {
		t.Fatal(err)
	}
	gate, err := r.Claim(context.Background(), ClaimCommand{Project: "p", Goal: "goal-id", CommandID: "gate", ReplayClass: ReplaySideEffectFree})
	if err != nil || gate.Request == nil {
		t.Fatal(gate, err)
	}
	return r, *gate.Request
}
