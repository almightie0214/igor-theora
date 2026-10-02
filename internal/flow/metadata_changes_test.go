package flow

import (
	"database/sql"
	"errors"
	"testing"
)

func TestMetadataChangesCommitReplayRollbackAndSubscribers(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	first, cancel, err := r.SubscribeMetadataChanges()
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	second, cancelSecond, err := r.SubscribeMetadataChanges()
	if err != nil {
		t.Fatal(err)
	}
	defer cancelSecond()
	if _, err := r.QueryTaskList(t.Context(), b.Project); err != nil {
		t.Fatal(err)
	}
	metadataSignal(t, first, false)
	request := ScopePreviewRequest{Project: b.Project, Selection: ExecutionScopeSelection{Mode: ScopeProject}}
	command := scopeApprovalDraft(t, r, request, "metadata-scope")
	receipt, err := r.ApproveExecutionScope(t.Context(), command)
	if err != nil {
		t.Fatal(err)
	}
	metadataSignal(t, first, true)
	metadataSignal(t, second, true)
	if _, err := r.ApproveExecutionScope(t.Context(), command); err != nil {
		t.Fatal(err)
	}
	metadataSignal(t, first, false)
	// Eventless scope state writes must still invalidate after commit.
	receipt.Active = false
	if err := r.store.write(t.Context(), func(tx *sql.Tx) error { return persistExecutionScope(t.Context(), tx, receipt) }); err != nil {
		t.Fatal(err)
	}
	metadataSignal(t, first, true)
	sentinel := errors.New("rollback")
	if err := r.store.write(t.Context(), func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(t.Context(), "UPDATE flow_execution_scopes SET revision=revision+1 WHERE project=?", b.Project); err != nil {
			return err
		}
		return sentinel
	}); !errors.Is(err, sentinel) {
		t.Fatal(err)
	}
	metadataSignal(t, first, false)
	control := SetExecutionPausedCommand{Project: b.Project, CommandID: "metadata-pause", ExpectedScopeRevision: receipt.Revision, Paused: true, Reason: "pause"}
	if _, err := r.SetExecutionPaused(t.Context(), caller, control); err != nil {
		t.Fatal(err)
	}
	metadataSignal(t, first, true)
	if _, err := r.SetExecutionPaused(t.Context(), caller, control); err != nil {
		t.Fatal(err)
	}
	metadataSignal(t, first, false)
	// A slow subscriber retains one dirty bit, rather than one event per commit.
	metadataSignal(t, second, true)
	metadataSignal(t, second, false)
	cancel()
	cancel()
	r.Shutdown()
	if _, ok := <-second; ok {
		t.Fatal("shutdown did not close subscriber")
	}
	if _, _, err := r.SubscribeMetadataChanges(); !errors.Is(err, ErrRuntimeUnavailable) {
		t.Fatal(err)
	}
}

func TestMetadataChangesExternalStartStop(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	changed, cancel, err := r.SubscribeMetadataChanges()
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	target := ExecutionTarget{Kind: TargetProject, Project: b.Project}
	preview, err := r.PreviewExecutionStart(t.Context(), caller, ExecutionStartPreviewRequest{Target: target, Mode: StartExact})
	if err != nil {
		t.Fatal(err)
	}
	metadataSignal(t, changed, false)
	startFromPreview(t, r, caller, preview, "external-start")
	metadataSignal(t, changed, true)
	if _, err := r.StopExecution(t.Context(), caller, StopExecutionCommand{Target: target, CommandID: "external-stop", Reason: "stop"}); err != nil {
		t.Fatal(err)
	}
	metadataSignal(t, changed, true)
}

func metadataSignal(t *testing.T, changed <-chan struct{}, want bool) {
	t.Helper()
	select {
	case _, ok := <-changed:
		if !ok || !want {
			t.Fatalf("unexpected notification or close: open=%v want=%v", ok, want)
		}
	default:
		if want {
			t.Fatal("missing committed metadata notification")
		}
	}
}
