package studio

import (
	"context"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func approveFlowFixture(t testing.TB, r flow.Root, project flow.ProjectKey) {
	t.Helper()
	ctx := context.Background()
	caller := flow.ExecutionControlCaller{Project: project, Principal: "fixture", Operator: true, AuthorityRevision: "fixture"}
	current, err := r.QueryExecutionScope(ctx, project)
	if err != nil {
		t.Fatal(err)
	}
	if current.Active {
		return
	}
	p, err := r.PreviewExecutionStart(ctx, caller, flow.ExecutionStartPreviewRequest{Target: flow.ExecutionTarget{Kind: flow.TargetProject, Project: project}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = r.StartExecution(ctx, caller, flow.StartExecutionCommand{Target: p.Target, CommandID: "fixture-start", Mode: p.Mode, ExpectedHoldGeneration: p.HoldGeneration, ExpectedScopeRevision: p.ScopeRevision, ExpectedGraphs: p.Graphs, PreviewDigest: p.Digest, Reason: "explicit fixture Start"})
	if err != nil {
		t.Fatal(err)
	}
}
