package flow

import (
	"context"
	"strconv"
	"testing"
)

// Legacy lifecycle fixtures explicitly approve their published inventory before
// starting execution. Scope/policy tests instead submit their own exact commands.
func approveClaimFixture(t *testing.T, r Root, project ProjectKey) {
	t.Helper()
	approvePolicyFixture(t, r, project)
	scope, err := r.QueryExecutionScope(context.Background(), project)
	if err != nil {
		t.Fatal(err)
	}
	request := ScopePreviewRequest{Project: project, Selection: ExecutionScopeSelection{Mode: ScopeProject}}
	command := scopeApprovalDraft(t, r, request, "fixture-scope-"+strconv.FormatUint(scope.Revision, 10))
	if _, err = r.ApproveExecutionScope(context.Background(), command); err != nil {
		t.Fatal(err)
	}
}

func approvePolicyFixture(t *testing.T, r Root, project ProjectKey) {
	t.Helper()
	limits := ExecutionLimits{Concurrency: 1024}
	caller := ExecutionPolicyCaller{Project: project, Principal: "fixture", Operator: true, AuthorityRevision: "fixture", CrewCeiling: limits, ProjectCeiling: limits}
	current, err := r.QueryExecutionPolicy(context.Background(), caller, project, 0)
	if err != nil {
		t.Fatal(err)
	}
	if current.Revision != 0 {
		return
	}
	if _, err = r.UpdateExecutionPolicy(context.Background(), caller, UpdateExecutionPolicyCommand{Project: project, CommandID: "fixture-policy", Limits: limits, Reason: "explicit fixture approval"}); err != nil {
		t.Fatal(err)
	}
}
