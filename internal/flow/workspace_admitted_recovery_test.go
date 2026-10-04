package flow

import (
	"errors"
	"reflect"
	"testing"
)

func TestWorkspaceOperationAdmittedTakeoverKeepsOriginalAcknowledgement(t *testing.T) {
	r, origin, current, receipt, history := workspaceReceiptTakeover(t)
	stop := successResult(current)
	stop.CommandID, stop.ResultID = "admitted-takeover-stop", "admitted-takeover-stop"
	stop.Class, stop.EffectState, stop.Outputs = "effect_unknown", "unknown", nil
	if _, err := r.Settle(t.Context(), stop); err != nil {
		t.Fatal(err)
	}
	source := readOperationSource(t, r, origin, "workspace")
	// Studio's current admission observation changes, not the original allocation.
	receipt.NoModelAdmission = false
	if err := r.AcceptWorkspaceOperation(t.Context(), source, receipt); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatal("changed immutable acknowledgement was accepted", err)
	}
	requestOwnerStart(t, r, current, "admitted-takeover-task-request")
	if err := r.AcceptWorkspaceOperation(t.Context(), source, receipt); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatal("Task intent treated an admitted Run as workspace-only recovery", err)
	}
	if after := readOperationSource(t, r, origin, "workspace"); !reflect.DeepEqual(after, source) {
		t.Fatal("admission observation rewrote original operation or stopped result", after)
	}
	if after := workspaceOperationHistory(t, r, origin); !reflect.DeepEqual(after, history) {
		t.Fatal("admission observation changed the original acknowledgement")
	}
	if runtimeExecutionLive(&r.store.runtime, ExecutionClaim{Project: origin.Project, RunID: origin.RunID}) {
		t.Fatal("old execution unexpectedly live")
	}
	assertCount(t, r.store.db.QueryRow(`SELECT count(*) FROM flow_execution_resources WHERE project=? AND run_id=?`, origin.Project, origin.RunID), 1, "lost original resource history")
	assertCount(t, r.store.db.QueryRow(`SELECT count(*) FROM flow_receipts WHERE project=? AND command_id=?`, origin.Project, "workspace-recovered-"+origin.RunID), 0, "admitted work gained workspace continuation")
}
