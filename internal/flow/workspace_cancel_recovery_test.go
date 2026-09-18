package flow

import (
	"errors"
	"reflect"
	"testing"
)

func TestWorkspaceOperationCancellationRequiresCurrentTaskWake(t *testing.T) {
	for name, fixture := range map[string]func(*testing.T) (Root, ExecutionRequest){"implement": workspaceImplementFixture, "fix": workspaceFixFixture} {
		t.Run(name, func(t *testing.T) {
			r, q := fixture(t)
			source, receipt := stopWorkspaceOperation(t, r, q, "cancelled")
			workspace, err := r.ReadWorkspaceRecoverySource(t.Context(), q.Project, q.RunID)
			if err != nil {
				t.Fatal(err)
			}
			assertCancelledWorkspaceProtected(t, r, source, receipt, workspace)
			wake := requestOwnerWake(t, r, q, "cancelled-workspace-continue")
			withdrawWorkspaceWake(t, r, q, wake)
			assertCancelledWorkspaceProtected(t, r, source, receipt, workspace)
			requestOwnerWake(t, r, q, "current-workspace-continue")
			if err := r.ValidateWorkspaceRecovery(t.Context(), workspace, receipt.Path); err != nil {
				t.Fatal("current Task intent did not permit original workspace recovery", err)
			}
			if err := r.AcceptWorkspaceOperation(t.Context(), source, receipt); err != nil {
				t.Fatal(err)
			}
			assertRecoveredWorkspaceNextRun(t, r, source, receipt, workspace)
		})
	}
}

func assertCancelledWorkspaceProtected(t *testing.T, r Root, source ExecutionOperationSource, receipt WorkspaceOperationReceipt, workspace WorkspaceRecoverySource) {
	t.Helper()
	q := source.Request
	checks := []error{
		r.ValidateExecutionOperationRecovery(t.Context(), source, q.Resources),
		r.ValidateWorkspaceRecovery(t.Context(), workspace, receipt.Path),
		r.AcceptWorkspaceOperation(t.Context(), source, receipt),
		r.ConfirmWorkspaceRecovery(t.Context(), WorkspaceRecoveryReceipt{Source: workspace, Path: receipt.Path, Digest: receipt.Digest}),
	}
	for i, err := range checks {
		if !errors.Is(err, ErrResumeDenied) {
			t.Fatalf("canceled workspace path %d bypassed current Task intent: %v", i, err)
		}
	}
	if after := readOperationSource(t, r, q, "workspace"); !reflect.DeepEqual(after, source) {
		t.Fatal("blocked cancellation mutated original claim, result or operation", after)
	}
	assertDevelopmentRunSlot(t, r, q.RunID, "quarantined")
	assertCount(t, r.store.db.QueryRow(`SELECT count(*) FROM flow_receipts WHERE project=? AND (command_id=? OR command_id=?)`, q.Project, "workspace-operation-"+q.RunID, "workspace-recovered-"+q.RunID), 0, "blocked cancellation persisted workspace eligibility")
}

func withdrawWorkspaceWake(t *testing.T, r Root, q ExecutionRequest, wake ExecutionWakeReceipt) {
	t.Helper()
	caller := ownerWakeCaller(q)
	pause, err := r.SetExecutionPaused(t.Context(), caller, SetExecutionPausedCommand{Project: q.Project, CommandID: "withdraw-workspace-intent",
		ExpectedScopeRevision: wake.ScopeRevision, ExpectedRevision: wake.ControlRevision, Paused: true, Reason: "withdraw resume intent"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.SetExecutionPaused(t.Context(), caller, SetExecutionPausedCommand{Project: q.Project, CommandID: "unpause-without-workspace-intent",
		ExpectedScopeRevision: wake.ScopeRevision, ExpectedRevision: pause.Revision, Reason: "allow unrelated work"}); err != nil {
		t.Fatal(err)
	}
}
