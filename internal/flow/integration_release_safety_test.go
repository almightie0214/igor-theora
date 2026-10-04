package flow

import (
	"context"
	"testing"
)

func TestIntegrationReleaseRejectsActiveStaleAndForgedSource(t *testing.T) {
	r, c := conflictFixture(t, false)
	queue, err := r.QueryIntegrationQueue(context.Background(), "repo:refs/heads/main")
	if err != nil {
		t.Fatal(err)
	}
	cmd := SettleIntegrationReservationCommand{Project: c.Project, CommandID: "release", SourceRun: c.RunID, Reservation: queue[0].Identity, ExpectedWorkflowRun: queue[0].WorkflowRun}
	if _, err := r.SettleIntegrationReservation(context.Background(), cmd); err == nil {
		t.Fatal("active source released")
	}
	settleConflict(t, r, c)
	valid := conflictReleaseCommand(t, r)
	for _, mutate := range []func(*SettleIntegrationReservationCommand){
		func(c *SettleIntegrationReservationCommand) { c.SourceRun = "forged" },
		func(c *SettleIntegrationReservationCommand) { c.ExpectedWorkflowRun += "-foreign" },
		func(c *SettleIntegrationReservationCommand) { c.Project = "other" },
	} {
		bad := valid
		mutate(&bad)
		if _, err := r.SettleIntegrationReservation(context.Background(), bad); err == nil {
			t.Fatal("invalid source released", bad)
		}
	}
}

func TestIntegrationJoinedUnknownIntentPreservesEvidenceWithoutOccupancy(t *testing.T) {
	r, admission := integrationPublishFixture(t)
	if _, err := r.AdmitIntegration(context.Background(), admission); err != nil {
		t.Fatal(err)
	}
	q := admission.Request
	var before, after []byte
	if err := r.store.db.QueryRow("SELECT evidence FROM flow_integration_intents WHERE project=? AND run_id=?", q.Project, q.RunID).Scan(&before); err != nil {
		t.Fatal(err)
	}
	result := successResult(q)
	result.CommandID, result.ResultID = "park-result", "park-result"
	result.Class, result.EffectState, result.Outputs = "parked", "settled", nil
	joinExecutionFixture(t, r, q.Project, q.RunID)
	if _, err := r.Settle(context.Background(), result); err != nil {
		t.Fatal(err)
	}
	c := SettleIntegrationReservationCommand{Project: q.Project, CommandID: "release", SourceRun: q.RunID, Reservation: q.Integration.Identity, ExpectedWorkflowRun: q.WorkflowRun}
	out, err := r.SettleIntegrationReservation(context.Background(), c)
	if err != nil || !out.Released || out.TargetQuarantined {
		t.Fatal(out, err)
	}
	var state string
	if err := r.store.db.QueryRow("SELECT evidence,state FROM flow_integration_intents WHERE project=? AND run_id=?", q.Project, q.RunID).Scan(&after, &state); err != nil || string(before) != string(after) || state != "unknown" {
		t.Fatal("scheduling release rewrote unresolved publication", state, err)
	}

}

func TestIntegrationParkedGateRequiresFreshAttempt(t *testing.T) {
	r, q := integrationPreparedGate(t)
	result := successResult(q)
	result.CommandID, result.ResultID = "budget-result", "budget-result"
	result.Class, result.Outputs = "budget_exhausted", nil
	result.Checkpoint = []byte("checkpoint")
	result.BudgetEvidence = "old-budget"
	joinExecutionFixture(t, r, q.Project, q.RunID)
	if _, err := r.Settle(context.Background(), result); err != nil {
		t.Fatal(err)
	}
	resume := ResumeParkedCommand{Project: q.Project, CommandID: "resume", ExpectedRun: q.RunID, BudgetReference: "new-budget"}
	if _, err := r.ResumeParked(context.Background(), resume); err == nil {
		t.Fatal("stale gate resumed")
	}
	release := SettleIntegrationReservationCommand{Project: q.Project, CommandID: "release", SourceRun: q.RunID, Reservation: q.Integration.Identity, ExpectedWorkflowRun: q.WorkflowRun}
	out, err := r.SettleIntegrationReservation(context.Background(), release)
	if err != nil || !out.Released {
		t.Fatal(out, err)
	}
	c := ReenterIntegrationCommand{Project: q.Project, CommandID: "reenter", Reservation: release.Reservation, SourceRun: q.RunID, ExpectedWorkflowRun: q.WorkflowRun, BudgetReference: "new-budget"}
	receipt, err := r.ReenterIntegration(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	next, err := r.Claim(context.Background(), ClaimCommand{Project: q.Project, Goal: q.Goal, CommandID: "fresh"})
	if err != nil || next.Request == nil || next.Request.WorkUnit != receipt.Prepare {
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
	joinExecutionFixture(t, r, c.Project, c.RunID)
	if _, err := r.SettleDevelopment(context.Background(), c, DevelopmentExpansionApplication{Plan: plan}); err != nil {
		t.Fatal(err)
	}
	gate, err := r.Claim(context.Background(), ClaimCommand{Project: "p", Goal: "goal-id", CommandID: "gate", ReplayClass: ReplaySideEffectFree})
	if err != nil || gate.Request == nil {
		t.Fatal(gate, err)
	}
	return r, *gate.Request
}

func TestIntegrationObservedResultDoesNotReleaseLiveExecutor(t *testing.T) {
	r, q := integrationPreparedGate(t)
	result := successResult(q)
	result.CommandID, result.ResultID = "observed-gate-result", "observed-gate-result"
	result.Class, result.Outputs, result.Outcome = "parked", nil, ""
	if _, err := r.ObserveExecution(t.Context(), result); err != nil {
		t.Fatal(err)
	}
	command := SettleIntegrationReservationCommand{Project: q.Project, CommandID: "observed-release", SourceRun: q.RunID, Reservation: q.Integration.Identity, ExpectedWorkflowRun: q.WorkflowRun}
	if _, err := r.SettleIntegrationReservation(t.Context(), command); err == nil {
		t.Fatal("observation released live executor")
	}
	assertIntegrationReservationHeld(t, r, q.Integration.Identity)
	joinExecutionFixture(t, r, q.Project, q.RunID)
	if _, err := r.Settle(t.Context(), result); err != nil {
		t.Fatal(err)
	}
	out, err := r.SettleIntegrationReservation(t.Context(), command)
	if err != nil || !out.Released {
		t.Fatal("joined executor did not release", out, err)
	}
}

func TestIntegrationReleaseChecksOnlyActualTargetWriters(t *testing.T) {
	for _, sameTarget := range []bool{false, true} {
		t.Run(map[bool]string{false: "independent", true: "same-target"}[sameTarget], func(t *testing.T) {
			r, q := integrationPreparedGate(t)
			result := successResult(q)
			result.CommandID, result.ResultID = "observed-gate-result", "observed-gate-result"
			result.Class, result.Outputs, result.Outcome = "parked", nil, ""
			joinExecutionFixture(t, r, q.Project, q.RunID)
			if _, err := r.Settle(t.Context(), result); err != nil {
				t.Fatal(err)
			}
			integrationReady(t, r, "other", "other-target", 0)
			work := currentFixtureWork(t, r, ExecutionRequest{Project: "other", Goal: "goal-id", Task: "task-id"}, WorkID(DevelopmentPrepare))
			key := "independent-key"
			if sameTarget {
				key = q.Integration.IntegrationGitTargetKey
			}
			other := claimOperation(t, r, ClaimCommand{Project: "other", Goal: "goal-id", CommandID: "writer", Resources: map[WorkID]ExecutionResources{work: {EffectKeys: []string{key}}}})
			command := SettleIntegrationReservationCommand{Project: q.Project, CommandID: "release-writer-check", SourceRun: q.RunID, Reservation: q.Integration.Identity, ExpectedWorkflowRun: q.WorkflowRun}
			out, err := r.SettleIntegrationReservation(t.Context(), command)
			if sameTarget {
				if err == nil || out.Released {
					t.Fatal("actual shared target writer released", out, err)
				}
				assertIntegrationReservationHeld(t, r, q.Integration.Identity)
				joinExecutionFixture(t, r, other.Project, other.RunID)
				out, err = r.SettleIntegrationReservation(t.Context(), command)
			}
			if err != nil || !out.Released {
				t.Fatal("unrelated writer blocked release", out, err)
			}
		})
	}
}
