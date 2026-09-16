package flow

import (
	"context"
	"crypto/sha256"
	"errors"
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
	reopened := reopenOperationRuntime(t, r)
	operation := ExecutionOperation{ID: "process-worker-call", Key: "repo", State: "active"}
	caller, pause := confirmPausedProcessOperation(t, reopened, original, operation)
	assertRunOperationProtection(t, reopened, original, "")
	c.CommandID = "paused-takeover"
	if blocked, claimErr := reopened.Claim(ctx, c); claimErr != nil || blocked.Request != nil || blocked.Reason != "execution_paused" {
		t.Fatal("settlement bypassed pause", blocked, claimErr)
	}
	if _, err := reopened.SetExecutionPaused(ctx, caller, SetExecutionPausedCommand{Project: original.Project, CommandID: "unpause", ExpectedRevision: pause.Revision, ExpectedScopeRevision: original.ScopeRevision, Reason: "continue after settlement"}); err != nil {
		t.Fatal(err)
	}
	c.CommandID = "takeover"
	current := claimOperation(t, reopened, c)
	if !current.ResumeExisting || current.RunID != original.RunID {
		t.Fatal("same Run was not transferred", current)
	}
	if ok, err := reopened.ReserveExecutionOperation(ctx, current, "capture", "repo"); !ok || err != nil {
		t.Fatal("completed native effect held the next Git operation", ok, err)
	}
	assertRunOperationProtection(t, reopened, current, "active_execution")
}

func assertRunOperationProtection(t *testing.T, r Root, q ExecutionRequest, owner string) {
	t.Helper()
	detail, err := r.QueryRunDetail(context.Background(), q.Project, q.Goal, q.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if owner == "" && len(detail.Operations) != 0 {
		t.Fatal("settled operation remained protected", detail.Operations)
	}
	if owner != "" && (len(detail.Operations) != 1 || detail.Operations[0].OwnerState != owner) {
		t.Fatal("operation owner projection", detail.Operations)
	}
}

func reopenOperationRuntime(t *testing.T, r Root) Root {
	t.Helper()
	reopened, err := Open(context.Background(), r.store.db)
	if err != nil {
		t.Fatal(err)
	}
	if err = reopened.Initialize(context.Background(), RuntimePolicy{Capacity: 3, LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	return reopened
}

func confirmPausedProcessOperation(t *testing.T, r Root, original ExecutionRequest, operation ExecutionOperation) (ExecutionPolicyCaller, ExecutionControlReceipt) {
	t.Helper()
	ctx := context.Background()
	limits := ExecutionLimits{Concurrency: 1024}
	caller := ExecutionPolicyCaller{Project: original.Project, Principal: "operator", Operator: true, AuthorityRevision: "settlement", CrewCeiling: limits, ProjectCeiling: limits}
	pause, err := r.SetExecutionPaused(ctx, caller, SetExecutionPausedCommand{Project: original.Project, CommandID: "pause", ExpectedScopeRevision: original.ScopeRevision, Paused: true, Reason: "verify settlement-only confirmation"})
	if err != nil {
		t.Fatal(err)
	}
	command := ConfirmToolOperationCommand{Project: original.Project, CommandID: "confirm-process", RunID: original.RunID, Operation: operation, Receipt: sha256.Sum256([]byte("Studio exact completed native receipt"))}
	missing := command
	missing.CommandID, missing.Receipt = "missing-process-receipt", [32]byte{}
	if _, err = r.ConfirmToolOperation(ctx, missing); err == nil {
		t.Fatal("missing source receipt accepted")
	}
	confirmed, err := r.ConfirmToolOperation(ctx, command)
	if err != nil || confirmed.Replayed {
		t.Fatal(confirmed, err)
	}
	confirmed, err = r.ConfirmToolOperation(ctx, command)
	if err != nil || !confirmed.Replayed {
		t.Fatal("receipt replay", confirmed, err)
	}
	changed := command
	changed.CommandID, changed.Receipt = "changed-process-receipt", sha256.Sum256([]byte("different receipt"))
	if _, err = r.ConfirmToolOperation(ctx, changed); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatal("conflicting late receipt accepted", err)
	}
	return caller, pause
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

func TestStaleTakeoverReacquiresProjectCapacity(t *testing.T) {
	ctx := context.Background()
	r, _, c := operationFixture(t)
	c.Resources["n-a"] = ExecutionResources{WritePaths: c.Resources["n-a"].WritePaths, OperationKeys: []string{"repo-a"}}
	c.Resources["n-b"] = ExecutionResources{WritePaths: c.Resources["n-b"].WritePaths, OperationKeys: []string{"repo-b"}}
	a := claimOperation(t, r, c)
	limitProjectConcurrency(t, r, a.Project, 1)
	if ok, err := r.ReserveExecutionOperation(ctx, a, "process-a", "repo-a"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	reopened, err := Open(ctx, r.store.db)
	if err != nil {
		t.Fatal(err)
	}
	if err = reopened.Initialize(ctx, RuntimePolicy{Capacity: 2, LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	c.CommandID = "current-b"
	b := claimOperation(t, reopened, c)
	if b.RunID == a.RunID {
		t.Fatal("unsettled stale operation was taken over")
	}
	operation := ExecutionOperation{ID: "process-a", Key: "repo-a", State: "active"}
	command := ConfirmToolOperationCommand{Project: a.Project, CommandID: "settle-a", RunID: a.RunID, Operation: operation, Receipt: sha256.Sum256([]byte("completed process a"))}
	if _, err = reopened.ConfirmToolOperation(ctx, command); err != nil {
		t.Fatal(err)
	}
	c.CommandID = "takeover-a"
	blocked, err := reopened.Claim(ctx, c)
	if err != nil || blocked.Request != nil || blocked.Reason != "capacity_wait" {
		t.Fatal("stale takeover exceeded Project capacity", blocked, err)
	}
}

func TestToolOperationConfirmationRollsBackAndRetries(t *testing.T) {
	ctx := context.Background()
	r, _, c := operationFixture(t)
	q := claimOperation(t, r, c)
	if ok, err := r.ReserveExecutionOperation(ctx, q, "process-retry", "repo"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	command := ConfirmToolOperationCommand{Project: q.Project, CommandID: "confirm-fail", RunID: q.RunID, Operation: ExecutionOperation{ID: "process-retry", Key: "repo", State: "active"}, Receipt: sha256.Sum256([]byte("completed"))}
	if _, err := r.store.db.Exec(`CREATE TRIGGER fail_confirmation_receipt BEFORE INSERT ON flow_receipts WHEN NEW.command_id='confirm-fail' BEGIN SELECT RAISE(ABORT,'lost confirmation receipt'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ConfirmToolOperation(ctx, command); err == nil {
		t.Fatal("injected confirmation failure accepted")
	}
	var state string
	var confirmations int
	if err := r.store.db.QueryRow(`SELECT state,(SELECT count(*) FROM flow_execution_operation_confirmations WHERE project=? AND run_id=? AND operation_id='process-retry') FROM flow_execution_operations WHERE project=? AND run_id=? AND operation_id='process-retry'`, q.Project, q.RunID, q.Project, q.RunID).Scan(&state, &confirmations); err != nil || state != "active" || confirmations != 0 {
		t.Fatal("failed confirmation partially committed", state, confirmations, err)
	}
	if _, err := r.store.db.Exec(`DROP TRIGGER fail_confirmation_receipt`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ConfirmToolOperation(ctx, command); err != nil {
		t.Fatal("confirmation retry failed", err)
	}
}

func TestToolOperationNoIntentRequiresStaleEpoch(t *testing.T) {
	ctx := context.Background()
	r, _, c := operationFixture(t)
	q := claimOperation(t, r, c)
	if ok, err := r.ReserveExecutionOperation(ctx, q, "file-agent-call", "repo"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	command := ConfirmToolOperationCommand{Project: q.Project, CommandID: "file-not-started", RunID: q.RunID, Operation: ExecutionOperation{ID: "file-agent-call", Key: "repo", State: "active"}, Receipt: sha256.Sum256([]byte("Studio exact no-intent observation")), NotStarted: true}
	if _, err := r.ConfirmToolOperation(ctx, command); !errors.Is(err, ErrOperationOwnerActive) {
		t.Fatal("current executor absence was treated as no-effect", err)
	}
	reopened := reopenOperationRuntime(t, r)
	if _, err := reopened.ConfirmToolOperation(ctx, command); err != nil {
		t.Fatal("stale no-intent operation did not settle", err)
	}
	var state string
	if err := reopened.store.db.QueryRow(`SELECT state FROM flow_execution_operations WHERE project=? AND run_id=? AND operation_id='file-agent-call'`, q.Project, q.RunID).Scan(&state); err != nil || state != "settled" {
		t.Fatal(state, err)
	}
}

func limitProjectConcurrency(t *testing.T, r Root, project ProjectKey, concurrency int) {
	t.Helper()
	limits := ExecutionLimits{Concurrency: 1024}
	caller := ExecutionPolicyCaller{Project: project, Principal: "operator", Operator: true, AuthorityRevision: "takeover-limit", CrewCeiling: limits, ProjectCeiling: limits}
	current, err := r.QueryExecutionPolicy(context.Background(), caller, project, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = r.UpdateExecutionPolicy(context.Background(), caller, UpdateExecutionPolicyCommand{Project: project, CommandID: "limit-project", ExpectedRevision: current.Revision, Limits: ExecutionLimits{Concurrency: concurrency}, Reason: "test stale takeover capacity"})
	if err != nil {
		t.Fatal(err)
	}
}
