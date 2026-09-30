package flow

import "testing"

func TestInvestigationFreshPerspectiveBindsExactSourceAndStableContext(t *testing.T) {
	r, c, source := acceptedInvestigationFixture(t, func(p *InvestigationPlan) { p.FreshPerspective = true })
	decision, err := r.ApplyInvestigation(t.Context(), c)
	if err != nil || !decision.Resumed {
		t.Fatal(decision, err)
	}
	receipt, err := r.Claim(t.Context(), ClaimCommand{Project: c.Project, Goal: source.Goal, CommandID: "fresh-perspective-claim"})
	if err != nil || receipt.Request == nil {
		t.Fatal(receipt, err)
	}
	material, err := r.ReadClaimMaterial(t.Context(), *receipt.Request)
	if err != nil {
		t.Fatal(err)
	}
	continuation := material.WorkUnit.InvestigationContinuation
	if continuation == nil || !continuation.FreshPerspective || continuation.SourceRun != source.Run || continuation.SourceResultDigest != source.ResultDigest {
		t.Fatal("accepted perspective lost exact source evidence", continuation)
	}
	original, err := r.QueryCurrentWorkflow(t.Context(), c.Project, source.Task)
	if err != nil || original.ID != receipt.Request.WorkflowRun {
		t.Fatal("new perspective changed WorkflowRun", original, err)
	}
}
