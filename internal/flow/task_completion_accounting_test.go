package flow

import "testing"

func TestTaskCompletionUnadmittedFreshWorkRetainsAccountingAncestors(t *testing.T) {
	r, c, _ := taskCompletionRestartFixture(t)
	original := c.SourceWork
	for attempt := range 2 {
		receipt, err := r.RecoverTaskCompletion(t.Context(), c)
		if err != nil {
			t.Fatal(err)
		}
		claim, err := r.Claim(t.Context(), ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: c.CommandID + "-claim"})
		if err != nil || claim.Request == nil {
			t.Fatal(claim, err)
		}
		stop := successResult(*claim.Request)
		stop.CommandID, stop.ResultID = c.CommandID+"-stop", c.CommandID+"-result"
		stop.Class, stop.Outcome, stop.Outputs = "fatal_failure", "", nil
		stop.Reason = "admission_failed"
		if _, err = r.Settle(t.Context(), stop); err != nil {
			t.Fatal(err)
		}
		lineage, err := r.QueryTaskCompletionLineage(t.Context(), c.Project, c.Goal, c.Task)
		if err != nil {
			t.Fatal(err)
		}
		c.ExpectedWorkflowRun = receipt.WorkflowRun
		c.SourceWork, c.SourceRun = claim.Request.WorkUnit, claim.Request.RunID
		c.CommandID += "-next"
		for _, run := range lineage.Runs {
			if run.Run == c.SourceRun {
				c.ResultDigest = run.ResultDigest
			}
		}
		binding, err := r.QueryTaskCompletionRecoveryBinding(t.Context(), c)
		if err != nil || len(binding.Sources) != attempt+2 || binding.Sources[0].WorkUnit != string(original) {
			t.Fatal("missing flat ancestry", binding, err)
		}
		c.OwnerEvidence = &TaskCompletionOwnerEvidence{FreshEligible: true, Sources: binding.Sources}
	}
}
