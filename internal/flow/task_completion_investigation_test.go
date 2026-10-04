package flow

import "testing"

func TestFailedInvestigationExposesExactOutcomeForCompletionRecovery(t *testing.T) {
	r, c, _ := taskCompletionRestartFixture(t)
	item := failedInvestigationOutcome(t, r, c.Project)
	before := item.Run
	c = completionCommandForInvestigation(t, r, item.Source)
	if _, err := r.store.db.Exec(`UPDATE flow_work_progress SET retry_count=2 WHERE project=? AND workflow_id=? AND id=?`, c.Project, c.ExpectedWorkflowRun, c.SourceWork); err != nil {
		t.Fatal(err)
	}
	recovered, err := r.RecoverTaskCompletion(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "owner-recovered-claim"})
	if err != nil || claim.Request == nil || claim.Request.WorkUnit != recovered.WorkUnit || claim.Request.WorkflowRun != c.ExpectedWorkflowRun || claim.Request.FreshRecovery == nil {
		t.Fatal("same-Start recovery did not dispatch exact owner work", claim, err)
	}
	var retries int
	if err = r.store.db.QueryRow(`SELECT retry_count FROM flow_work_progress WHERE project=? AND workflow_id=? AND id=?`, c.Project, c.ExpectedWorkflowRun, recovered.WorkUnit).Scan(&retries); err != nil || retries != 2 {
		t.Fatal("automatic recovery reset retry allowance", retries, err)
	}
	if len(claim.Request.FreshRecovery.Sources) == 0 || claim.Request.FreshRecovery.SourceRun != c.SourceRun {
		t.Fatal("automatic recovery lost accounting source", claim.Request.FreshRecovery)
	}
	detail, err := r.QueryRunDetail(t.Context(), c.Project, c.Goal, before)
	if err != nil || detail.Class != "fatal_failure" {
		t.Fatal("recovery rewrote failed result", detail, err)
	}
}

func TestCompletionRunnerWaitsForMaestroInvestigationDecision(t *testing.T) {
	r, c, _ := taskCompletionRestartFixture(t)
	waiting, err := r.taskCompletionAwaitsInvestigation(t.Context(), c)
	if err != nil || !waiting {
		t.Fatal("completion recovery bypassed pending Maestro decision", waiting, err)
	}
}

// Read the public failed-analysis projection before recovery mutates work progress.
func failedInvestigationOutcome(t *testing.T, r Root, project ProjectKey) InvestigationQuery {
	t.Helper()
	items, err := r.QueryInvestigations(t.Context(), project)
	if err != nil || len(items) != 1 {
		t.Fatal(items, err)
	}
	item := items[0]
	if item.State != WorkFailed || item.Run == "" || item.Wait == nil || item.Wait.Run != item.Run || item.Wait.EffectState != "settled" || item.Wait.ResumeSupported {
		t.Fatal("failed analysis outcome hidden", item)
	}
	return item
}
