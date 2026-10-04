package flow

import (
	"database/sql"
	"testing"
)

// This is a Flow component test: preceding readiness artifacts and owner
// evidence are fixtures, not proof of a successful model or external effect.
func TestTaskCompletionNewStartAfterReservedReviewDoesNotBorrowCandidate(t *testing.T) {
	r, stop := integrationReviewFixture(t)
	var source ExecutionRequest
	if err := r.store.write(t.Context(), func(tx *sql.Tx) error {
		var err error
		source, _, err = r.store.settlementRun(t.Context(), tx, stop)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	stop.CommandID, stop.ResultID = "blocked-reserved-review", "blocked-reserved-review"
	stop.Class, stop.Reason, stop.EffectState = "parked", "work_blocked", "settled"
	stop.Outcome, stop.Outputs, stop.ReviewIntegration = "", nil, nil
	stop.RemainingWork = "review the same candidate with clarified instructions"
	stop.Stop = &WorkStop{Reason: "need operator clarification", Completed: []string{}, Remaining: []string{stop.RemainingWork}, Evidence: []string{"same reserved candidate"}, ResumeCondition: "clarification received", NextAction: "continue independent review"}
	if _, err := r.Settle(t.Context(), stop); err != nil {
		t.Fatal(err)
	}
	prior, err := r.QueryCurrentWorkflow(t.Context(), source.Project, source.Task)
	if err != nil {
		t.Fatal(err)
	}
	started := startFreshWorkflowRecovery(t, r, source)
	assertFreshWorkflowClaim(t, r, source, prior, started)
}
