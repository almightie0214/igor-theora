package flow

import (
	"errors"
	"reflect"
	"testing"
)

func TestWorkspaceOperationCancellationRequiresCurrentTaskStart(t *testing.T) {
	for name, fixture := range map[string]func(*testing.T) (Root, ExecutionRequest){"implement": workspaceImplementFixture, "fix": workspaceFixFixture} {
		t.Run(name, func(t *testing.T) {
			r, q := fixture(t)
			source, receipt := stopWorkspaceOperation(t, r, q, "cancelled")
			workspace, err := r.ReadWorkspaceRecoverySource(t.Context(), q.Project, q.RunID)
			if err != nil {
				t.Fatal(err)
			}
			assertCancelledWorkspaceProtected(t, r, source, receipt, workspace)
			start := requestOwnerStart(t, r, q, "cancelled-workspace-continue")
			withdrawWorkspaceStart(t, r, q, start)
			assertCancelledWorkspaceProtected(t, r, source, receipt, workspace)
			requestOwnerStart(t, r, q, "current-workspace-continue")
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
		blocked := errors.Is(err, ErrResumeDenied) || i < 2 && errors.Is(err, ErrExecutionHeld)
		if !blocked {
			t.Fatalf("canceled workspace path %d bypassed current Task intent: %v", i, err)
		}
	}
	if after := readOperationSource(t, r, q, "workspace"); !reflect.DeepEqual(after, source) {
		t.Fatal("blocked cancellation mutated original claim, result or operation", after)
	}
	assertDevelopmentRunSlot(t, r, q.RunID, "quarantined")
	assertCount(t, r.store.db.QueryRow(`SELECT count(*) FROM flow_receipts WHERE project=? AND (command_id=? OR command_id=?)`, q.Project, "workspace-operation-"+q.RunID, "workspace-recovered-"+q.RunID), 0, "blocked cancellation persisted workspace eligibility")
}

func withdrawWorkspaceStart(t *testing.T, r Root, q ExecutionRequest, start ExecutionStartReceipt) {
	t.Helper()
	caller := ownerWakeCaller(q)
	_, err := r.StopExecution(t.Context(), caller, StopExecutionCommand{Target: ExecutionTarget{Kind: TargetTask, Project: q.Project, Goal: q.Goal, Task: q.Task},
		CommandID: "withdraw-workspace-intent", Reason: "withdraw start intent"})
	if err != nil || start.CommandID == "" {
		t.Fatal(err)
	}
}
