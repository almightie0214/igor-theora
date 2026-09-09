package studio

import (
	"context"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func approveFlowFixture(t testing.TB, r flow.Root, project flow.ProjectKey) {
	t.Helper()
	ctx := context.Background()
	limits := flow.ExecutionLimits{Concurrency: 1024}
	caller := flow.ExecutionPolicyCaller{Project: project, Principal: "fixture", Operator: true, AuthorityRevision: "fixture", CrewCeiling: limits, ProjectCeiling: limits}
	if _, err := r.UpdateExecutionPolicy(ctx, caller, flow.UpdateExecutionPolicyCommand{Project: project, CommandID: "fixture-policy", Limits: limits, Reason: "explicit fixture approval"}); err != nil {
		t.Fatal(err)
	}
	current, err := r.QueryExecutionScope(ctx, project)
	if err != nil {
		t.Fatal(err)
	}
	if current.Revision != 0 {
		return
	}
	p, err := r.PreviewExecutionScope(ctx, flow.ScopePreviewRequest{Project: project, Selection: flow.ExecutionScopeSelection{Mode: flow.ScopeProject}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = r.ApproveExecutionScope(ctx, flow.ApproveExecutionScopeCommand{Project: project, CommandID: "fixture-scope", Selection: p.Selection, ExpectedScopeRevision: p.ScopeRevision, ExpectedGraphs: p.Graphs, PreviewDigest: p.CandidateDigest})
	if err != nil {
		t.Fatal(err)
	}
}
