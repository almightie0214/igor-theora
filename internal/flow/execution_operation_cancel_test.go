package flow

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"reflect"
	"testing"
)

func TestCancelledGitOperationRequiresCurrentTaskIntent(t *testing.T) {
	for _, operation := range []string{"finalize", "prepare"} {
		t.Run(operation, func(t *testing.T) {
			r, q := cancelledGitOperationFixture(t, operation)
			if ok, err := r.ReserveExecutionOperation(t.Context(), q, operation, q.Resources.OperationKeys[0]); err != nil || !ok {
				t.Fatal(ok, err)
			}
			if err := r.SettleExecutionOperation(t.Context(), q, operation, false); err != nil {
				t.Fatal(err)
			}
			joinExecutionFixture(t, r, q.Project, q.RunID)
			stop := successResult(q)
			stop.CommandID, stop.ResultID = "cancelled-"+operation, "cancelled-"+operation
			stop.Class, stop.EffectState, stop.Outcome, stop.Outputs = "effect_unknown", "unknown", "", nil
			stop.Reason = "cancelled"
			if _, err := r.Settle(t.Context(), stop); err != nil {
				t.Fatal(err)
			}
			source := readOperationSource(t, r, q, operation)
			if err := r.ValidateExecutionOperationRecovery(t.Context(), source, q.Resources); !errors.Is(err, ErrResumeDenied) {
				t.Fatalf("cancelled %s allowed new owner mutation without current Task intent: %v", operation, err)
			}
			if after := readOperationSource(t, r, q, operation); !reflect.DeepEqual(after, source) {
				t.Fatal("refused recovery changed original protected source")
			}
			start := requestOwnerStart(t, r, q, "allow-cancelled-git")
			if err := r.ValidateExecutionOperationRecovery(t.Context(), source, q.Resources); err == nil {
				t.Fatal("new Start revived old native effect authority", err)
			}
			withdrawWorkspaceStart(t, r, q, start)
			if err := r.ValidateExecutionOperationRecovery(t.Context(), source, q.Resources); err == nil {
				t.Fatal("unpause revived withdrawn cancelled-work intent", err)
			}
		})
	}
}

func TestCancelledOwnerReceiptConfirmsEffectsWithoutAdvancingWork(t *testing.T) {
	r, q := ownerPrepareFixture(t)
	if ok, err := r.ReserveExecutionOperation(t.Context(), q, "prepare", q.Resources.OperationKeys[0]); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if err := r.SettleExecutionOperation(t.Context(), q, "prepare", false); err != nil {
		t.Fatal(err)
	}
	joinExecutionFixture(t, r, q.Project, q.RunID)
	stop := successResult(q)
	stop.CommandID, stop.ResultID = "cancelled-owner", "cancelled-owner"
	stop.Class, stop.EffectState, stop.Outputs, stop.Outcome, stop.Reason = "effect_unknown", "unknown", nil, "", "cancelled"
	if _, err := r.Settle(t.Context(), stop); err != nil {
		t.Fatal(err)
	}
	source := readOperationSource(t, r, q, "prepare")
	result := normalizedOwnerResult(t, r, q, DevelopmentPrepare)
	digest := sha256.Sum256([]byte("completed owner receipt"))
	original := source
	for range 2 {
		receipt, err := r.AcceptExecutionOperationResult(t.Context(), original, digest, result, "")
		if err != nil || len(receipt.Artifacts) != 0 {
			t.Fatal("completed receipt advanced cancelled workflow", receipt, err)
		}
		source = readOperationSource(t, r, q, "prepare")
		if source.Operation.State != "settled" {
			t.Fatal("inert owner evidence was not confirmed")
		}
	}
	assertCount(t, r.store.db.QueryRow(`SELECT count(*) FROM flow_receipts WHERE command_id=?`, "operation-result-"+q.RunID), 0, "cancelled work gained semantic acceptance")
	assertDevelopmentRunSlot(t, r, q.RunID, "quarantined")
	requestOwnerStart(t, r, q, "continue-completed-owner")
	accepted, err := r.AcceptExecutionOperationResult(t.Context(), source, digest, result, "")
	if err != nil || len(accepted.Artifacts) != 0 {
		t.Fatal("fresh workflow consumed old cancelled producer", accepted, err)
	}
	after := readOperationSource(t, r, q, "prepare")
	if !bytes.Equal(after.Result, source.Result) || after.ResultDigest != source.ResultDigest {
		t.Fatal("owner acceptance rewrote cancelled result")
	}
}

func cancelledGitOperationFixture(t *testing.T, operation string) (Root, ExecutionRequest) {
	t.Helper()
	if operation == "prepare" {
		return ownerPrepareFixture(t)
	}
	r, q := workspaceImplementFixture(t)
	joinInitialOwnerWorkspace(t, r, q)
	result := normalizedOwnerResult(t, r, q, DevelopmentImplement)
	joinExecutionFixture(t, r, q.Project, q.RunID)
	if _, err := r.SettleDevelopmentResult(t.Context(), result, ""); err != nil {
		t.Fatal(err)
	}
	return r, claimOperation(t, r, ClaimCommand{Project: q.Project, Goal: q.Goal, CommandID: "cancel-finalizer", Resources: map[WorkID]ExecutionResources{"B-finalize": q.Resources}})
}
