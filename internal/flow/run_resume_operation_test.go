package flow

import (
	"errors"
	"testing"
)

func TestEndedAuthorityRequiresPhysicalJoinBeforeSameWorkspaceReuse(t *testing.T) {
	r, _, c := operationFixture(t)
	q := claimOperation(t, r, c)
	reserveOperation(t, r, q, "process-original", "repo")
	if _, err := r.store.db.Exec("UPDATE flow_work_progress SET state='pending' WHERE project=? AND current_execution=?", q.Project, q.RunID); err != nil {
		t.Fatal(err)
	}
	for work := range c.Resources {
		c.Resources[work] = q.Resources
	}
	c.CommandID = "after-authority-ended"
	if got, err := r.Claim(t.Context(), operationClaimScope(t, r, c)); err != nil || got.Request != nil || got.Reason != "resource_wait" {
		t.Fatal("ended authority admitted work without native cleanup", got, err)
	}
	if err := r.ReleaseExecutionOperationResources(t.Context(), releaseOperationCommand(q, "process-original", "repo")); err != nil {
		t.Fatal(err)
	}
	if err := r.ReleaseExecutionResources(t.Context(), ExecutionClaim{Project: q.Project, RunID: q.RunID}); err != nil {
		t.Fatal(err)
	}
	c.CommandID = "after-cleanup"
	current := claimOperation(t, r, c)
	if err := r.ValidateExecutionProcessAvailable(t.Context(), current, "process-next", "repo"); err != nil {
		t.Fatal("cleanup retained generic process fence", err)
	}
	reserveOperation(t, r, current, "process-next", "repo")
	if ok, err := r.ReserveExecutionOperation(t.Context(), q, "process-original", "repo"); ok || !errors.Is(err, ErrStaleRun) {
		t.Fatal("original expired claim regained authority", ok, err)
	}
}

func TestOperationDoesNotRepeatOriginalIntegrationIntent(t *testing.T) {
	r, c := confirmationFixture(t)
	// No lease or same-ID reacquisition exists; the original intent is immutable.
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: c.Project, Goal: "goal-id", CommandID: "unknown-publication"})
	if err != nil || claim.Request != nil {
		t.Fatal("unknown publication gained fresh dispatch", claim, err)
	}
	intent, err := r.QueryIntegrationIntent(t.Context(), c.Project, c.Evidence.Intent)
	if err != nil || intent.State != "unknown" {
		t.Fatal("observation rewrote original uncertainty", intent, err)
	}
	if _, err := r.ConfirmIntegration(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	claim, err = r.Claim(t.Context(), ClaimCommand{Project: c.Project, Goal: "goal-id", CommandID: "confirmed-publication"})
	if err != nil || claim.Request == nil || claim.Request.Task != "downstream" || claim.Request.RunID == c.Evidence.RunID {
		t.Fatal("owner confirmation failed to progress without republishing", claim, err)
	}
}
