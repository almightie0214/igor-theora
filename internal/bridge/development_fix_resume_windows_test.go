//go:build theora_fixture && windows

package bridge

import (
	"context"
	"github.com/almightie0214/igor-theora/internal/flow"
	"testing"
)

func resumeDevelopmentFixFixture(t *testing.T, rt *bridgeRuntime, q flow.ExecutionRequest, b AgentBinding) (flow.ExecutionRequest, AgentBinding) {
	t.Helper()
	// Implement consumed the approved two-step cumulative budget naturally.
	// No SQL accounting edits or prebuilt executor receipt are needed.
	executeDevelopmentFixture(t, rt, q, b)
	detail, err := rt.root.flow.QueryRunDetail(context.Background(), q.Project, q.Goal, q.RunID)
	if err != nil || detail.Class != "budget_exhausted" {
		t.Fatal(detail, err)
	}
	workspace := readDevelopmentWorkspace(t, b.Development.WorktreeRoot)
	b.Development.Workspace = &workspace
	_, err = rt.root.flow.ResumeParked(context.Background(), flow.ResumeParkedCommand{Project: q.Project, CommandID: "resume-isolated", ExpectedRun: q.RunID, BudgetReference: "new-fix-budget"})
	if err != nil {
		t.Fatal(err)
	}
	limit := *b.Budget.MaxSteps
	limit.Value = 10
	b.Budget.MaxSteps = &limit
	next := developmentClaim(t, rt, "resumed-isolated", developmentResources(currentDevelopmentBundle(t, rt), b.Development.WorktreeRoot, b.Development.Repository, b.Development.Target.Key))
	if next.ContinuationRun != q.RunID {
		t.Fatal("missing continuation fence")
	}
	return next, b
}
