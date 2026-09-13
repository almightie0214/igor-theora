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
	if _, err = r.SettleDevelopment(ctx, c, DevelopmentExpansionApplication{Plan: plan}); err != nil {
		t.Fatal(err)
	}
	gate, err := r.Claim(ctx, ClaimCommand{Project: "p", Goal: "goal-id", CommandID: "gate", ReplayClass: ReplayUnknown, Resources: map[NodeID]ExecutionResources{NodeID(DevelopmentGate): {WritePaths: []string{t.TempDir()}, EffectKeys: []string{"gate-repository"}}}})
	if err != nil || gate.Request == nil {
		t.Fatal(gate, err)
	}
	return r, *gate.Request, candidate
}

func TestConfirmedGateRetainsResultAndReentersFreshPreparation(t *testing.T) {
	ctx := context.Background()
	r, q, candidate := confirmationGateFixture(t)
	if ok, err := r.ReserveExecutionOperation(ctx, q, "gate", "gate-repository"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if err := r.SettleExecutionOperation(ctx, q, "gate", false); err != nil {
		t.Fatal(err)
	}
	result := successResult(q)
	result.CommandID, result.ResultID = "stopped-gate", "stopped-gate"
	result.Class, result.EffectState, result.Outputs = "effect_unknown", "unknown", nil
	if _, err := r.Settle(ctx, result); err != nil {
		t.Fatal(err)
	}
	var before []byte
	if err := r.store.db.QueryRow("SELECT result FROM flow_runs WHERE project=? AND id=?", q.Project, q.RunID).Scan(&before); err != nil {
		t.Fatal(err)
	}
	source, err := r.ReadGateRecoverySource(ctx, q.Project, q.RunID)
	if err != nil {
		t.Fatal(err)
	}
	c := ConfirmGateStoppedCommand{Project: q.Project, CommandID: "confirmed-stop", Run: q.RunID, ResultDigest: source.ResultDigest, Candidate: candidate, Resources: q.Resources, Gate: ReviewGateReference{Path: "owner/receipt", Digest: sha256.Sum256([]byte("receipt"))}}
	bad := c
	bad.Candidate.Object = "other"
	if err = r.ConfirmGateStopped(ctx, bad); err == nil {
		t.Fatal("other candidate confirmed")
	}
	assertGateResourceMismatchRetained(t, r, c, q)
	if err = r.ConfirmGateStopped(ctx, c); err != nil {
		t.Fatal(err)
	}
	if err = r.ConfirmGateStopped(ctx, c); err != nil {
		t.Fatal("confirmation replay", err)
	}
	var after []byte
	if err = r.store.db.QueryRow("SELECT result FROM flow_runs WHERE project=? AND id=?", q.Project, q.RunID).Scan(&after); err != nil || !bytes.Equal(before, after) {
		t.Fatal("original result changed", err)
	}
	assertConfirmedGateFreshReentry(t, r, q)
}

func assertConfirmedGateFreshReentry(t *testing.T, r Root, q ExecutionRequest) {
	t.Helper()
	ctx := context.Background()
	release := SettleIntegrationReservationCommand{Project: q.Project, CommandID: "release", Reservation: q.Integration.Identity, SourceRun: q.RunID, ExpectedRevision: q.ExecutionGraph}
	out, err := r.SettleIntegrationReservation(ctx, release)
	if err != nil || !out.Released || len(out.Quarantined) != 0 {
		t.Fatal(out, err)
	}
	reentered, err := r.ReenterIntegration(ctx, ReenterIntegrationCommand{Project: q.Project, CommandID: "reenter", Reservation: release.Reservation, SourceRun: q.RunID, ExpectedRevision: q.ExecutionGraph, BudgetReference: "authorized-recovery", MaxRounds: 3})
	if err != nil {
		t.Fatal(err)
	}
	next, err := r.Claim(ctx, ClaimCommand{Project: q.Project, Goal: q.Goal, CommandID: "fresh-prepare"})
	if err != nil || next.Request == nil || next.Request.Node != reentered.Prepare {
		t.Fatal(next, err)
	}
}

func assertGateResourceMismatchRetained(t *testing.T, r Root, c ConfirmGateStoppedCommand, q ExecutionRequest) {
	t.Helper()
	ctx := context.Background()
	for _, scope := range []ExecutionResources{{EffectKeys: []string{"other"}, WritePaths: q.Resources.WritePaths}, {EffectKeys: q.Resources.EffectKeys, WritePaths: []string{t.TempDir()}}} {
		bad := c
		bad.Resources = scope
		if err := r.ConfirmGateStopped(ctx, bad); err == nil {
			t.Fatal("unconfirmed resources released")
		}
		var slots, confirmations int
		if err := r.store.db.QueryRow("SELECT count(*) FROM flow_slots WHERE project=? AND run_id=?", q.Project, q.RunID).Scan(&slots); err != nil {
			t.Fatal(err)
		}
		if err := r.store.db.QueryRow("SELECT count(*) FROM flow_gate_confirmations WHERE project=? AND run_id=?", q.Project, q.RunID).Scan(&confirmations); err != nil || slots != 1 || confirmations != 0 {
			t.Fatal("partial resource settlement", err)
		}
	}
}
