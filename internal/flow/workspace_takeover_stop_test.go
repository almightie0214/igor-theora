package flow

import (
	"bytes"
	"crypto/sha256"
	"path/filepath"
	"testing"
)

func TestWorkspaceOperationOldReceiptCannotChangeReplacementStop(t *testing.T) {
	r, origin, next, owner, before := workspaceReceiptTakeover(t)
	stop := successResult(next)
	stop.CommandID, stop.ResultID = "replacement-stop", "replacement-stop"
	stop.Class, stop.EffectState, stop.Outputs, stop.Reason = "effect_unknown", "unknown", nil, "cancelled"
	if _, err := r.Settle(t.Context(), stop); err != nil {
		t.Fatal(err)
	}
	var originalStop []byte
	if err := r.store.db.QueryRow("SELECT result FROM flow_execution_records WHERE project=? AND id=?", next.Project, next.RunID).Scan(&originalStop); err != nil {
		t.Fatal(err)
	}
	source := readOperationSource(t, r, origin, "workspace")
	if err := r.AcceptWorkspaceOperation(t.Context(), source, owner); err != nil {
		t.Fatal("original receipt replay failed", err)
	}
	var result []byte
	if err := r.store.db.QueryRow("SELECT result FROM flow_execution_records WHERE project=? AND id=?", next.Project, next.RunID).Scan(&result); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(result, originalStop) {
		t.Fatal("old receipt changed successor result")
	}
	if after := workspaceOperationHistory(t, r, origin); !bytes.Equal(before[0], after[0]) || !bytes.Equal(before[1], after[1]) {
		t.Fatal("old receipt changed origin bytes")
	}
}
func workspaceReceiptTakeover(t *testing.T) (Root, ExecutionRequest, ExecutionRequest, WorkspaceOperationReceipt, [2][]byte) {
	t.Helper()
	r, origin := workspaceImplementFixture(t)
	if ok, err := r.ReserveExecutionOperation(t.Context(), origin, "workspace", origin.Resources.OperationKeys[0]); !ok || err != nil {
		t.Fatal(ok, err)
	}
	owner := WorkspaceOperationReceipt{Path: filepath.Join(origin.Resources.WritePaths[0], "source"), Digest: sha256.Sum256([]byte("original allocation receipt")), NoModelAdmission: true}
	if err := r.AcceptWorkspaceOperation(t.Context(), readOperationSource(t, r, origin, "workspace"), owner); err != nil {
		t.Fatal(err)
	}
	before := workspaceOperationHistory(t, r, origin)
	r, next := takeoverRecordedOperation(t, r, origin)
	return r, origin, next, owner, before
}

func workspaceOperationHistory(t *testing.T, r Root, origin ExecutionRequest) (out [2][]byte) {
	t.Helper()
	if err := r.store.db.QueryRow(`SELECT result_identity FROM flow_receipts WHERE project=? AND command_id=?`, origin.Project, "workspace-operation-"+origin.RunID).Scan(&out[0]); err != nil {
		t.Fatal(err)
	}
	if err := r.store.db.QueryRow(`SELECT claim FROM flow_execution_operations WHERE project=? AND run_id=? AND operation_id='workspace'`, origin.Project, origin.RunID).Scan(&out[1]); err != nil {
		t.Fatal(err)
	}
	return out
}
