package flow

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
)

func TestWorkspaceOperationTakeoverCancellationKeepsOriginalReceipt(t *testing.T) {
	r, origin, next, owner, before := workspaceReceiptTakeover(t)
	stop := successResult(next)
	stop.CommandID, stop.ResultID = "stop-workspace-after-takeover", "stop-workspace-after-takeover"
	stop.Class, stop.EffectState, stop.Outputs, stop.Reason = "effect_unknown", "unknown", nil, "cancelled"
	if _, err := r.Settle(t.Context(), stop); err != nil {
		t.Fatal(err)
	}
	source := readOperationSource(t, r, origin, "workspace")
	if err := r.AcceptWorkspaceOperation(t.Context(), source, owner); !errors.Is(err, ErrResumeDenied) {
		t.Fatal("old allocation receipt bypassed the stopped claim's explicit intent", err)
	}
	requestOwnerStart(t, r, next, "resume-workspace-after-takeover-stop")
	workspace, err := r.ReadWorkspaceRecoverySource(t.Context(), origin.Project, origin.RunID)
	if err != nil || !reflect.DeepEqual(workspace.Request, origin) {
		t.Fatal("current canceled claim could not recover its original allocation", workspace, err)
	}
	assertWorkspaceTakeoverAcceptanceFences(t, r, source, owner)
	if err := r.AcceptWorkspaceOperation(t.Context(), source, owner); err != nil {
		t.Fatal(err)
	}
	assertRecoveredWorkspaceNextRun(t, r, source, owner, workspace)
	if after := workspaceOperationHistory(t, r, origin); !bytes.Equal(before[0], after[0]) || !bytes.Equal(before[1], after[1]) {
		t.Fatal("later canceled-claim acceptance rewrote original allocation evidence")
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

func assertWorkspaceTakeoverAcceptanceFences(t *testing.T, r Root, source ExecutionOperationSource, owner WorkspaceOperationReceipt) {
	t.Helper()
	stale := source
	stale.CurrentEpoch, stale.CurrentClaimToken = source.Request.Epoch, source.Request.ClaimToken
	if err := r.AcceptWorkspaceOperation(t.Context(), stale, owner); !errors.Is(err, ErrStaleRun) {
		t.Fatal("historical producer authority was accepted as the current stopped claim", err)
	}
	if _, err := r.store.db.Exec(`CREATE TRIGGER takeover_workspace_acceptance_fault BEFORE INSERT ON flow_receipts WHEN NEW.command_id LIKE 'workspace-recovered-%' BEGIN SELECT RAISE(ABORT,'lost stopped-takeover acceptance'); END`); err != nil {
		t.Fatal(err)
	}
	if err := r.AcceptWorkspaceOperation(t.Context(), source, owner); err == nil {
		t.Fatal("stopped takeover ignored acceptance receipt failure")
	}
	if after := readOperationSource(t, r, source.Request, "workspace"); !reflect.DeepEqual(after, source) {
		t.Fatal("failed stopped-takeover acceptance changed original evidence", after)
	}
	assertDevelopmentRunSlot(t, r, source.Request.RunID, "quarantined")
	assertCount(t, r.store.db.QueryRow(`SELECT count(*) FROM flow_receipts WHERE project=? AND command_id=?`, source.Request.Project, "workspace-recovered-"+source.Request.RunID), 0, "failed acceptance left a continuation receipt")
	if _, err := r.store.db.Exec(`DROP TRIGGER takeover_workspace_acceptance_fault`); err != nil {
		t.Fatal(err)
	}
}
