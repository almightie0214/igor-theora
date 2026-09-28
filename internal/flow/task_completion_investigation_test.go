package flow

import "testing"

func TestFailedInvestigationExposesExactOutcomeForCompletionRecovery(t *testing.T) {
	r, c, _ := taskCompletionRestartFixture(t)
	items, err := r.QueryInvestigations(t.Context(), c.Project)
	if err != nil || len(items) != 1 {
		t.Fatal(items, err)
	}
	item := items[0]
	if item.State != NodeFailed || item.Run == "" || item.Wait == nil || item.Wait.Run != item.Run || item.Wait.EffectState != "settled" || item.Wait.ResumeSupported {
		t.Fatal("failed analysis outcome hidden", item)
	}
	before := item.Run
	if _, err = r.RecoverTaskCompletion(t.Context(), c); err != nil {
		t.Fatal(err)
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
