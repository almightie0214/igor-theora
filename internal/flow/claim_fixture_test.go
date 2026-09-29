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
	caller := claimFixtureCaller(project)
	preview, err := r.PreviewExecutionStart(context.Background(), caller, ExecutionStartPreviewRequest{Target: ExecutionTarget{Kind: TargetProject, Project: project}})
	if err != nil {
		t.Fatal(err)
	}
	command := StartExecutionCommand{Target: preview.Target, CommandID: "fixture-start-" + strconv.FormatUint(preview.ScopeRevision, 10), Mode: preview.Mode, ExpectedHoldGeneration: preview.HoldGeneration, ExpectedScopeRevision: preview.ScopeRevision, ExpectedGraphs: preview.Graphs, PreviewDigest: preview.Digest, Reason: "explicit fixture start"}
	if _, err = r.StartExecution(context.Background(), caller, command); err != nil {
		t.Fatal(err)
	}
}

func claimFixtureCaller(project ProjectKey) ExecutionPolicyCaller {
	limits := ExecutionLimits{}
	return ExecutionPolicyCaller{Project: project, Principal: "fixture", Operator: true, AuthorityRevision: "fixture", CrewCeiling: limits, ProjectCeiling: limits}
}

func approvePolicyFixture(t *testing.T, r Root, project ProjectKey) {
	t.Helper()
	caller := claimFixtureCaller(project)
	current, err := r.QueryExecutionPolicy(context.Background(), caller, project, 0)
	if err != nil {
		t.Fatal(err)
	}
	if current.Revision != 0 {
		return
	}
	if _, err = r.UpdateExecutionPolicy(context.Background(), caller, UpdateExecutionPolicyCommand{Project: project, CommandID: "fixture-policy", Limits: caller.CrewCeiling, Reason: "explicit fixture approval"}); err != nil {
		t.Fatal(err)
	}
}
