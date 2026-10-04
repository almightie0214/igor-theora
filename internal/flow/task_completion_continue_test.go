package flow

import "testing"

func TestTaskCompletionNewStartDoesNotContinueFailedAnalysisSource(t *testing.T) {
	r, c, _ := taskCompletionRestartFixture(t)
	source := restartFixtureSource(c)
	prior, err := r.QueryCurrentWorkflow(t.Context(), c.Project, c.Task)
	if err != nil {
		t.Fatal(err)
	}
	started := startFreshWorkflowRecovery(t, r, source)
	q := assertFreshWorkflowClaim(t, r, source, prior, started)
	if q.ContinuationRun != "" || len(q.Checkpoint) != 0 || q.WorkUnit == c.SourceWork {
		t.Fatal("new Start continued original implementation", q)
	}
}
