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
	if err := r.AcceptWorkspaceOperation(t.Context(), source, receipt); !errors.Is(err, ErrResumeDenied) {
		t.Fatal("admitted work must be an owner-local refusal, not a changed acknowledgement", err)
	}
	requestOwnerStart(t, r, current, "admitted-takeover-task-request")
	if err := r.AcceptWorkspaceOperation(t.Context(), source, receipt); !errors.Is(err, ErrResumeDenied) {
		t.Fatal("Task intent treated an admitted Run as workspace-only recovery", err)
	}
	if after := readOperationSource(t, r, origin, "workspace"); !reflect.DeepEqual(after, source) {
		t.Fatal("admission observation rewrote original operation or stopped result", after)
	}
	if after := workspaceOperationHistory(t, r, origin); !reflect.DeepEqual(after, history) {
		t.Fatal("admission observation changed the original acknowledgement")
	}
	assertDevelopmentRunSlot(t, r, origin.RunID, "quarantined")
	assertCount(t, r.store.db.QueryRow(`SELECT count(*) FROM flow_receipts WHERE project=? AND command_id=?`, origin.Project, "workspace-recovered-"+origin.RunID), 0, "admitted work gained workspace continuation")
}
