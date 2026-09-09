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
	request := ScopePreviewRequest{Project: b.Project, Selection: ExecutionScopeSelection{Mode: ScopeProject}}
	if _, err = r.ApproveExecutionScope(ctx, scopeApprovalDraft(t, r, request, "approve")); err != nil {
		t.Fatal(err)
	}
	claim, err = r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "no-policy"})
	if err != nil || claim.Request != nil || claim.Reason != "execution_policy_required" {
		t.Fatal(claim, err)
	}
}
