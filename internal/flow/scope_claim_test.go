package flow

import (
	"context"
	"testing"
)

func TestScopeClaimRequiresApproval(t *testing.T) {
	r, b := previewFixture(t)
	ctx := context.Background()
	claim, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "unapproved"})
	if err != nil || claim.Request != nil || claim.Reason != "execution_scope_required" {
		t.Fatalf("unapproved claim: %+v %v", claim, err)
	}
	if counts := queryCounts(t, r); counts[2] != 0 || counts[3] != 0 {
		t.Fatal("unapproved claim created Run/slot", counts)
	}
	approveClaimFixture(t, r, b.Project)
	claim, err = r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "without-policy"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
}

func TestScopeClaimStartAdvancesDependencyWithoutSecondStart(t *testing.T) {
	r, b := previewFixture(t)
	approveClaimFixture(t, r, b.Project)
	first := scopeClaim(t, r, b, "claim-a")
	if first.Request == nil || first.Request.Task != "a" {
		t.Fatal(first)
	}
	revision := first.Request.ScopeRevision
	settleScopeTask(t, r, *first.Request)
	second := scopeClaim(t, r, b, "claim-b")
	if second.Request == nil || second.Request.Task != "b" || second.Request.ScopeRevision != revision {
		t.Fatal(second)
	}
}
