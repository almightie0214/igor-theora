package flow

import (
	"context"
	"testing"
)

func TestScopeClaimPublishConfirmationFencesSuccessor(t *testing.T) {
	r, command := confirmationFixture(t)
	ctx := context.Background()
	b, err := r.QueryBundle(ctx, command.Project, "goal-id", 0)
	if err != nil {
		t.Fatal(err)
	}
	approved := approveUntil(t, r, b, "through-publish", "task-id")
	if len(approved.Members) != 1 {
		t.Fatal(approved)
	}
	start := make(chan struct{})
	done := make(chan error, 1)
	go func() { <-start; _, err := r.ConfirmIntegration(ctx, command); done <- err }()
	close(start)
	racing := scopeClaim(t, r, b, "publish-race")
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if racing.Request != nil {
		t.Fatal("downstream claimed during Publish", racing)
	}
	assertConfirmationState(t, r, command)
	after := scopeClaim(t, r, b, "after-publish")
	if after.Request != nil || after.Reason != "execution_scope_excluded" {
		t.Fatal(after)
	}
}

func TestScopeClaimRepairExpansionRetainsApproval(t *testing.T) {
	r, c := developmentSettlementFixture(t)
	ctx := context.Background()
	before, err := r.QueryExecutionScope(ctx, c.Project)
	if err != nil {
		t.Fatal(err)
	}
	application := developmentApplication(t, r, c)
	if _, err := r.SettleDevelopment(ctx, c, application); err != nil {
		t.Fatal(err)
	}
	claim, err := r.Claim(ctx, ClaimCommand{Project: c.Project, Goal: "goal-id", CommandID: "expanded-fix"})
	if err != nil || claim.Request == nil || claim.Request.ScopeRevision != before.Revision {
		t.Fatal(claim, err)
	}
	if claim.Request.WorkUnit == WorkID(DevelopmentFix) {
		t.Fatal("repair revision not advanced", claim)
	}
	after, err := r.QueryExecutionScope(ctx, c.Project)
	if err != nil || after.Revision != before.Revision {
		t.Fatal(after, err)
	}
}
