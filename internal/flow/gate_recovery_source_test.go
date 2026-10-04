package flow

import (
	"bytes"
	"context"
	"crypto/sha256"
	"testing"
)

func confirmationGateFixture(t *testing.T) (Root, ExecutionRequest, ReviewCandidateReference) {
	t.Helper()
	ctx := context.Background()
	r := integrationRoot(t)
	integrationReady(t, r, "p", "repo/main", 0)
	claim, err := r.Claim(ctx, ClaimCommand{Project: "p", Goal: "goal-id", CommandID: "prepare", ReplayClass: ReplaySideEffectFree})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	candidate := ReviewCandidateReference{Object: "candidate", Digest: sha256.Sum256([]byte("candidate"))}
	c := developmentStageResult(*claim.Request, DevelopmentPrepare, DevelopmentClean, "prepared")
	c.Outputs[0].Payload = canonicalJSON(struct{ Candidate ReviewCandidateReference }{candidate})
	c.Outputs[0].Digest = sha256.Sum256(c.Outputs[0].Payload)
	plan, err := r.PlanDevelopment(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	joinExecutionFixture(t, r, claim.Request.Project, claim.Request.RunID)
	if _, err = r.SettleDevelopment(ctx, c, DevelopmentExpansionApplication{Plan: plan}); err != nil {
		t.Fatal(err)
	}
	gateID := currentFixtureWork(t, r, *claim.Request, WorkID(DevelopmentGate))
	gate, err := r.Claim(ctx, ClaimCommand{Project: "p", Goal: "goal-id", CommandID: "gate", ReplayClass: ReplayUnknown, Resources: map[WorkID]ExecutionResources{gateID: {WritePaths: []string{t.TempDir()}, EffectKeys: []string{"gate-repository"}}}})
	if err != nil || gate.Request == nil {
		t.Fatal(gate, err)
	}
	return r, *gate.Request, candidate
}

func TestConfirmedGateRetainsResultAndReentersFreshPreparation(t *testing.T) {
	ctx := context.Background()
	r, q, _ := confirmationGateFixture(t)
	if ok, err := r.ReserveExecutionOperation(ctx, q, "gate", "gate-repository"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if err := r.SettleExecutionOperation(ctx, q, "gate", false); err != nil {
		t.Fatal(err)
	}
	joinExecutionFixture(t, r, q.Project, q.RunID)
	result := successResult(q)
	result.CommandID, result.ResultID = "stopped-gate", "stopped-gate"
	result.Class, result.EffectState, result.Outputs = "effect_unknown", "unknown", nil
	if _, err := r.Settle(ctx, result); err != nil {
		t.Fatal(err)
	}
	var before []byte
	if err := r.store.db.QueryRow("SELECT result FROM flow_execution_records WHERE project=? AND id=?", q.Project, q.RunID).Scan(&before); err != nil {
		t.Fatal(err)
	}
	source := readOperationSource(t, r, q, "gate")
	c := operationConfirmation(source)
	assertGenericGateSourceMismatchRetained(t, r, q)
	if _, err := r.ConfirmExecutionOperation(ctx, c); err != nil {
		t.Fatal(err)
	}
	if receipt, err := r.ConfirmExecutionOperation(ctx, c); err != nil || !receipt.Replayed {
		t.Fatal("confirmation replay", receipt, err)
	}
	var after []byte
	if err := r.store.db.QueryRow("SELECT result FROM flow_execution_records WHERE project=? AND id=?", q.Project, q.RunID).Scan(&after); err != nil || !bytes.Equal(before, after) {
		t.Fatal("original result changed", err)
	}
	assertConfirmedGateFreshReentry(t, r, q)
}

func assertConfirmedGateFreshReentry(t *testing.T, r Root, q ExecutionRequest) {
	t.Helper()
	ctx := context.Background()
	release := SettleIntegrationReservationCommand{Project: q.Project, CommandID: "release", Reservation: q.Integration.Identity, SourceRun: q.RunID, ExpectedWorkflowRun: q.WorkflowRun}
	out, err := r.SettleIntegrationReservation(ctx, release)
	if err != nil || !out.Released || len(out.Quarantined) != 0 {
		t.Fatal(out, err)
	}
	reentered, err := r.ReenterIntegration(ctx, ReenterIntegrationCommand{Project: q.Project, CommandID: "reenter", Reservation: release.Reservation, SourceRun: q.RunID, ExpectedWorkflowRun: q.WorkflowRun, BudgetReference: "authorized-recovery"})
	if err != nil {
		t.Fatal(err)
	}
	next, err := r.Claim(ctx, ClaimCommand{Project: q.Project, Goal: q.Goal, CommandID: "fresh-prepare"})
	if err != nil || next.Request == nil || next.Request.WorkUnit != reentered.Prepare {
		t.Fatal(next, err)
	}
}

func assertGenericGateSourceMismatchRetained(t *testing.T, r Root, q ExecutionRequest) {
	t.Helper()
	for _, mutate := range []func(*ConfirmExecutionOperationCommand){
		func(c *ConfirmExecutionOperationCommand) { c.Receipt = [32]byte{} },
		func(c *ConfirmExecutionOperationCommand) { c.Source = nil },
		func(c *ConfirmExecutionOperationCommand) { c.Source.ResultDigest[0] ^= 1 },
		func(c *ConfirmExecutionOperationCommand) { c.Source.Request.Resources.EffectKeys = []string{"other"} },
		func(c *ConfirmExecutionOperationCommand) {
			c.Source.Request.Resources.WritePaths = []string{t.TempDir()}
		},
		func(c *ConfirmExecutionOperationCommand) {
			input := c.Source.Material.Inputs["preparation"]
			input.Payload = canonicalJSON(struct{ Candidate ReviewCandidateReference }{ReviewCandidateReference{Object: "foreign-candidate", Digest: sha256.Sum256([]byte("foreign"))}})
			input.Digest = sha256.Sum256(input.Payload)
			c.Source.Material.Inputs["preparation"] = input
		},
	} {
		c := operationConfirmation(readOperationSource(t, r, q, "gate"))
		mutate(&c)
		if _, err := r.ConfirmExecutionOperation(t.Context(), c); err == nil {
			t.Fatal("unverified Gate source or receipt accepted")
		}
		assertCount(t, r.store.db.QueryRow(`SELECT count(*) FROM flow_execution_resources WHERE project=? AND run_id=?`, q.Project, q.RunID), 1, "unverified receipt deleted original resource history")
		assertCount(t, r.store.db.QueryRow(`SELECT count(*) FROM flow_execution_operation_confirmations WHERE project=? AND run_id=?`, q.Project, q.RunID), 0, "unverified receipt partly persisted")
	}
}
