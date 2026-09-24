package flow

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"
)

func readOperationSource(t *testing.T, r Root, q ExecutionRequest, id string) ExecutionOperationSource {
	t.Helper()
	source, err := r.ReadExecutionOperationSource(t.Context(), q.Project, q.RunID, id)
	if err != nil {
		t.Fatal(err)
	}
	return source
}

func operationConfirmation(source ExecutionOperationSource) ConfirmExecutionOperationCommand {
	return ConfirmExecutionOperationCommand{Project: source.Request.Project, RunID: source.Request.RunID, CommandID: "confirmed-" + source.Operation.ID, Operation: source.Operation, Receipt: sha256.Sum256([]byte("Studio original receipt " + source.Operation.ID)), Source: &source}
}

func TestPendingExecutionOperationsIncludesAllOwners(t *testing.T) {
	r, _, c := operationFixture(t)
	ids := []string{"workspace", "prepare", "gate", "seal-submission", "finalize", "process-call", "file-call"}
	resources := c.Resources["n-a"]
	resources.OperationKeys = append([]string(nil), ids...)
	c.Resources["n-a"] = resources
	q := claimOperation(t, r, c)
	for _, id := range ids {
		if ok, err := r.ReserveExecutionOperation(t.Context(), q, id, id); !ok || err != nil {
			t.Fatal(id, ok, err)
		}
	}
	pending, err := r.PendingExecutionOperations(t.Context(), q.Project)
	if err != nil || len(pending) != len(ids) {
		t.Fatal(pending, err)
	}
	for _, item := range pending {
		source := readOperationSource(t, r, q, item.Operation.ID)
		if item.RunID != q.RunID || source.Operation != item.Operation || !reflect.DeepEqual(source.Request, q) || source.RunState != "running" || len(source.Result) != 0 {
			t.Fatal("pending projection lost origin", item, source)
		}
	}
}

func TestExecutionOperationSourceReadDoesNotAuthorizeMutation(t *testing.T) {
	r, _, c := operationFixture(t)
	q := claimOperation(t, r, c)
	if ok, err := r.ReserveExecutionOperation(t.Context(), q, "workspace", "repo"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	before := queryCounts(t, r)
	source := readOperationSource(t, r, q, "workspace")
	if before != queryCounts(t, r) {
		t.Fatal("source read wrote lifecycle state")
	}
	if err := r.ValidateExecutionOperationRecovery(t.Context(), source, q.Resources); !errors.Is(err, ErrOperationOwnerActive) {
		t.Fatal("source authorized live owner mutation", err)
	}
	r.store.writer.Lock()
	r.store.runtime.deadlines[q.RunID] = time.Now().Add(-time.Minute)
	r.store.writer.Unlock()
	if err := r.ValidateExecutionOperationRecovery(t.Context(), source, q.Resources); !errors.Is(err, ErrOperationOwnerActive) {
		t.Fatal("lease expiry alone authorized recovery", err)
	}
	reopened := reopenOperationRuntime(t, r)
	if err := reopened.ValidateExecutionOperationRecovery(t.Context(), source, q.Resources); !errors.Is(err, ErrStaleRun) {
		t.Fatal("old epoch snapshot accepted without re-observation", err)
	}
	current := readOperationSource(t, reopened, q, "workspace")
	if err := reopened.ValidateExecutionOperationRecovery(t.Context(), current, q.Resources); err != nil {
		t.Fatal("old owner recovery denied", err)
	}
	current.Material.Node.ExecutorKey = "forged"
	if err := reopened.ValidateExecutionOperationRecovery(t.Context(), current, q.Resources); !errors.Is(err, ErrStaleRun) {
		t.Fatal("modified source accepted", err)
	}
}

func TestExecutionOperationCrashReceiptPermitsOnlyOrdinarySameRunTakeover(t *testing.T) {
	for _, id := range []string{"workspace", "prepare", "gate", "seal-submission", "finalize"} {
		t.Run(id, func(t *testing.T) {
			r, _, c := operationFixture(t)
			q := claimOperation(t, r, c)
			if ok, err := r.ReserveExecutionOperation(t.Context(), q, id, "repo"); !ok || err != nil {
				t.Fatal(ok, err)
			}
			reopened := reopenOperationRuntime(t, r)
			c.CommandID = "before-owner-confirmation"
			current := claimOperation(t, reopened, c)
			assertSameRunOwnerTakeover(t, q, current)
			if err := reopened.ValidateExecutionOperationAvailable(t.Context(), current, "repo"); !errors.Is(err, ErrOperationProtected) {
				t.Fatal("takeover released original operation", err)
			}
			source := readOperationSource(t, reopened, q, id)
			command := operationConfirmation(source)
			if _, err := reopened.ConfirmExecutionOperation(t.Context(), command); err != nil {
				t.Fatal(err)
			}
			assertCrashOperationPreservesOriginalRun(t, reopened, q, id)
			if ok, err := reopened.ReserveExecutionOperation(t.Context(), current, id, "repo"); ok || !errors.Is(err, ErrOperationReplayed) {
				t.Fatal("original effect reserved twice", ok, err)
			}
			if result, err := reopened.ConfirmExecutionOperation(t.Context(), command); err != nil || !result.Replayed {
				t.Fatal("late exact receipt did not replay", result, err)
			}
			var raw []byte
			if err := reopened.store.db.QueryRow(`SELECT claim FROM flow_execution_operations WHERE project=? AND run_id=? AND operation_id=?`, q.Project, q.RunID, id).Scan(&raw); err != nil || !bytes.Equal(raw, canonicalJSON(q)) {
				t.Fatal("operation origin was rewritten", string(raw), err)
			}
		})
	}
}

func assertSameRunOwnerTakeover(t *testing.T, original, current ExecutionRequest) {
	t.Helper()
	if current.RunID != original.RunID || !current.ResumeExisting || current.Epoch == original.Epoch || current.ClaimToken == original.ClaimToken {
		t.Fatal("claim did not transfer the same Run", current)
	}
}

func assertCrashOperationPreservesOriginalRun(t *testing.T, r Root, q ExecutionRequest, id string) {
	t.Helper()
	after := readOperationSource(t, r, q, id)
	if !reflect.DeepEqual(after.Request, q) || after.RunState != "running" || len(after.Result) != 0 || after.ResultDigest != [32]byte{} {
		t.Fatal("crash confirmation fabricated a stopped result or claim", after)
	}
	if err := r.ValidateExecutionOperationRecovery(t.Context(), after, q.Resources); !errors.Is(err, ErrOperationReplayed) {
		t.Fatal("completed receipt authorized new effect", err)
	}
}

func TestExecutionOperationRecoveryRechecksCurrentScopeAndPause(t *testing.T) {
	for _, mode := range []string{"pause", "scope"} {
		t.Run(mode, func(t *testing.T) {
			r, b, c := operationFixture(t)
			q := claimOperation(t, r, c)
			if ok, err := r.ReserveExecutionOperation(t.Context(), q, "workspace", "repo"); !ok || err != nil {
				t.Fatal(ok, err)
			}
			r = reopenOperationRuntime(t, r)
			source := readOperationSource(t, r, q, "workspace")
			if err := r.ValidateExecutionOperationRecovery(t.Context(), source, q.Resources); err != nil {
				t.Fatal(err)
			}
			if mode == "pause" {
				changeWorkObservation(t, r, b, "control")
			} else {
				approveUntil(t, r, b, "revoke-source-task", "task-b")
			}
			if err := r.ValidateExecutionOperationRecovery(t.Context(), source, q.Resources); !errors.Is(err, ErrExecutionResumeBlocked) {
				t.Fatal("changed current permission accepted", err)
			}
			if _, err := r.ConfirmExecutionOperation(t.Context(), operationConfirmation(source)); err != nil {
				t.Fatal("permission withdrawal prevented evidence-only settlement", err)
			}
		})
	}
}

func TestExecutionOperationRecoveryRejectsChangedScopeAndForeignResources(t *testing.T) {
	r, _, c := operationFixture(t)
	q := claimOperation(t, r, c)
	if ok, err := r.ReserveExecutionOperation(t.Context(), q, "prepare", "repo"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	r = reopenOperationRuntime(t, r)
	source := readOperationSource(t, r, q, "prepare")
	if err := r.ValidateExecutionOperationRecovery(t.Context(), source, ExecutionResources{WritePaths: []string{t.TempDir()}}); err == nil {
		t.Fatal("foreign path authorized")
	}
	if err := r.ValidateExecutionOperationRecovery(t.Context(), source, ExecutionResources{OperationKeys: []string{"foreign-repository"}}); err == nil {
		t.Fatal("foreign operation authorized")
	}
	if _, err := r.store.db.Exec(`UPDATE flow_execution_resources SET resources='{}' WHERE project=? AND run_id=?`, q.Project, q.RunID); err != nil {
		t.Fatal(err)
	}
	if err := r.ValidateExecutionOperationRecovery(t.Context(), source, q.Resources); !errors.Is(err, ErrIntegrationReconciliationRequired) {
		t.Fatal("released scope authorized recovery", err)
	}
	if _, err := r.ConfirmExecutionOperation(t.Context(), operationConfirmation(source)); err != nil {
		t.Fatal("lost protection prevented completed-receipt accounting", err)
	}
}

func TestExecutionOperationConfirmationRejectsStaleSourceAndRollsBack(t *testing.T) {
	r, _, c := operationFixture(t)
	q := claimOperation(t, r, c)
	if ok, err := r.ReserveExecutionOperation(t.Context(), q, "workspace", "repo"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	command := operationConfirmation(readOperationSource(t, r, q, "workspace"))
	if err := r.SettleExecutionOperation(t.Context(), q, "workspace", false); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ConfirmExecutionOperation(t.Context(), command); !errors.Is(err, ErrStaleRun) {
		t.Fatal("stale operation state was accepted", err)
	}
	command = operationConfirmation(readOperationSource(t, r, q, "workspace"))
	if _, err := r.store.db.Exec(`CREATE TRIGGER fail_owner_receipt BEFORE INSERT ON flow_receipts WHEN NEW.command_id='confirmed-workspace' BEGIN SELECT RAISE(ABORT,'receipt write failed'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ConfirmExecutionOperation(t.Context(), command); err == nil {
		t.Fatal("receipt write failure was ignored")
	}
	var count int
	if err := r.store.db.QueryRow(`SELECT count(*) FROM flow_execution_operation_confirmations WHERE project=? AND run_id=?`, q.Project, q.RunID).Scan(&count); err != nil || count != 0 {
		t.Fatal("partial confirmation survived rollback", count, err)
	}
	if got := readOperationSource(t, r, q, "workspace"); got.Operation.State != "unknown" {
		t.Fatal("rollback released original protection", got)
	}
	if _, err := r.store.db.Exec(`DROP TRIGGER fail_owner_receipt`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ConfirmExecutionOperation(t.Context(), command); err != nil {
		t.Fatal(err)
	}
}

func TestExecutionOperationRecoveryRacesOrdinaryClaim(t *testing.T) {
	r, _, c := operationFixture(t)
	q := claimOperation(t, r, c)
	if ok, err := r.ReserveExecutionOperation(t.Context(), q, "workspace", "repo"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	r = reopenOperationRuntime(t, r)
	source := readOperationSource(t, r, q, "workspace")
	c.CommandID = "parallel-claim"
	var validation error
	var claim ClaimReceipt
	var claimErr error
	var wg sync.WaitGroup
	wg.Go(func() {
		validation = r.ValidateExecutionOperationRecovery(context.Background(), source, q.Resources)
	})
	wg.Go(func() { claim, claimErr = r.Claim(context.Background(), c) })
	wg.Wait()
	if claimErr != nil || claim.Request == nil {
		t.Fatal("observation takeover denied", claim, claimErr)
	}
	if validation != nil && !errors.Is(validation, ErrStaleRun) {
		t.Fatal("unexpected recovery race failure", validation)
	}
	if err := r.ValidateExecutionOperationAvailable(t.Context(), *claim.Request, "repo"); !errors.Is(err, ErrOperationProtected) {
		t.Fatal("takeover bypassed retained operation during recovery", err)
	}
	if err := r.ValidateExecutionOperationRecovery(t.Context(), source, q.Resources); !errors.Is(err, ErrStaleRun) {
		t.Fatal("old recovery snapshot survived takeover", err)
	}
}

func TestExecutionOperationRequiresActualActiveReservation(t *testing.T) {
	r, _, c := operationFixture(t)
	q := claimOperation(t, r, c)
	if err := r.ValidateExecutionOperation(t.Context(), q, "prepare", "repo"); err == nil {
		t.Fatal("dormant operation key authorized metadata effect")
	}
	if ok, err := r.ReserveExecutionOperation(t.Context(), q, "prepare", "repo"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if err := r.ValidateExecutionOperation(t.Context(), q, "prepare", "repo"); err != nil {
		t.Fatal("current exact operation rejected", err)
	}
	if err := r.ValidateExecutionOperation(t.Context(), q, "prepare", "other-repository"); err == nil {
		t.Fatal("foreign repository authorized")
	}
	wrong := q
	wrong.ClaimToken = "foreign-owner"
	if err := r.ValidateExecutionOperation(t.Context(), wrong, "prepare", "repo"); err == nil {
		t.Fatal("foreign claimant authorized")
	}
	if err := r.SettleExecutionOperation(t.Context(), q, "prepare", true); err != nil {
		t.Fatal(err)
	}
	if err := r.ValidateExecutionOperation(t.Context(), q, "prepare", "repo"); !errors.Is(err, ErrOperationProtected) {
		t.Fatal("completed operation authorized a new metadata effect", err)
	}
}
