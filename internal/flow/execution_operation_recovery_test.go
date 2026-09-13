package flow

import (
	"context"
	"crypto/sha256"
	"testing"
	"time"
)

func TestExecutionOperationCompletedReceiptAfterTakeover(t *testing.T) {
	ctx := context.Background()
	r, _, c := operationFixture(t)
	original := claimOperation(t, r, c)
	if ok, err := r.ReserveExecutionOperation(ctx, original, "process-worker-call", "repo"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	reopened, err := Open(ctx, r.store.db)
	if err != nil {
		t.Fatal(err)
	}
	if err = reopened.Initialize(ctx, RuntimePolicy{Capacity: 3, LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	c.CommandID = "takeover"
	current := claimOperation(t, reopened, c)
	if !current.ResumeExisting || current.RunID != original.RunID {
		t.Fatal("same Run was not transferred", current)
	}
	operations, err := reopened.PendingExecutionOperations(ctx, current)
	if err != nil || len(operations) != 1 {
		t.Fatal(operations, err)
	}
	receipt := sha256.Sum256([]byte("Studio exact completed native receipt"))
	if err = reopened.ConfirmProcessOperation(ctx, original, operations[0], receipt); err == nil {
		t.Fatal("stale owner confirmed an operation")
	}
	if err = reopened.ConfirmProcessOperation(ctx, current, operations[0], [32]byte{}); err == nil {
		t.Fatal("missing source receipt accepted")
	}
	if err = reopened.ConfirmProcessOperation(ctx, current, operations[0], receipt); err != nil {
		t.Fatal(err)
	}
	if err = reopened.ConfirmProcessOperation(ctx, current, operations[0], receipt); err != nil {
		t.Fatal("receipt replay", err)
	}
	if ok, err := reopened.ReserveExecutionOperation(ctx, current, "capture", "repo"); !ok || err != nil {
		t.Fatal("completed native effect held the next Git operation", ok, err)
	}
}

func TestExecutionOperationGateConfirmationRetainsOtherEffect(t *testing.T) {
	ctx := context.Background()
	r, q, candidate := confirmationGateFixture(t)
	if ok, err := r.ReserveExecutionOperation(ctx, q, "unrelated", "gate-repository"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if err := r.SettleExecutionOperation(ctx, q, "unrelated", false); err != nil {
		t.Fatal(err)
	}
	result := successResult(q)
	result.CommandID, result.ResultID = "other-stopped-gate", "other-stopped-gate"
	result.Class, result.EffectState, result.Outputs = "effect_unknown", "unknown", nil
	if _, err := r.Settle(ctx, result); err != nil {
		t.Fatal(err)
	}
	source, err := r.ReadGateRecoverySource(ctx, q.Project, q.RunID)
	if err != nil {
		t.Fatal(err)
	}
	c := ConfirmGateStoppedCommand{Project: q.Project, CommandID: "stop", Run: q.RunID, ResultDigest: source.ResultDigest, Candidate: candidate, Resources: q.Resources, Gate: ReviewGateReference{Path: "owner/receipt", Digest: sha256.Sum256([]byte("receipt"))}}
	if err = r.ConfirmGateStopped(ctx, c); err == nil {
		t.Fatal("Gate cleanup settled an unrelated effect")
	}
	var state string
	if err = r.store.db.QueryRow(`SELECT state FROM flow_execution_operations WHERE project=? AND run_id=?`, q.Project, q.RunID).Scan(&state); err != nil || state != "unknown" {
		t.Fatal("original uncertainty changed", state, err)
	}
}
