package flow

import (
	"errors"
	"testing"
)

func TestOperationTakeoverAfterLeaseExpiryRetainsProcessFence(t *testing.T) {
	r, _, c := operationFixture(t)
	q := claimOperation(t, r, c)
	reserveOperation(t, r, q, "process-original", "repo")
	r.store.runtime.deadlines[q.RunID] = r.store.runtime.policy.Now()
	c.CommandID = "lease-takeover"
	current := claimOperation(t, r, c)
	if current.RunID != q.RunID || current.Epoch != q.Epoch || current.ClaimToken == q.ClaimToken || !current.ResumeExisting {
		t.Fatal("lease takeover changed original Run", current)
	}
	if err := r.ValidateExecutionProcessAvailable(t.Context(), current, "process-next", "repo"); !errors.Is(err, ErrOperationProtected) {
		t.Fatal("old same-epoch writer escaped protection", err)
	}
	if err := r.ReleaseExecutionOperationResources(t.Context(), releaseOperationCommand(q, "process-original", "repo")); err != nil {
		t.Fatal(err)
	}
	if err := r.ValidateExecutionProcessAvailable(t.Context(), current, "process-next", "repo"); !errors.Is(err, ErrOperationProtected) {
		t.Fatal("cleanup removed remote mutation protection", err)
	}
	reserveOperation(t, r, current, "file-after-cleanup", "repo")
}

func TestOperationTakeoverDoesNotRepeatIntegrationIntent(t *testing.T) {
	r, c := confirmationFixture(t)
	r.store.runtime.deadlines[c.Evidence.RunID] = r.store.runtime.policy.Now()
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
