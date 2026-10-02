package flow

import (
	"database/sql"
	"reflect"
	"testing"
)

// This is a Flow component test: preceding readiness artifacts and owner
// evidence are fixtures, not proof of a successful model or external effect.
func TestTaskCompletionFreshReservedReviewAfterWorkBlocked(t *testing.T) {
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
	command := startFreshWorkflowRecovery(t, r, source)
	if command.Stage != DevelopmentReview {
		t.Fatal(command)
	}
	work, err := r.QueryTaskCompletionWork(t.Context(), command)
	if err != nil || work.Work.Stage != DevelopmentReview {
		t.Fatal(work, err)
	}
	recovered, err := r.RecoverTaskCompletion(t.Context(), command)
	if err != nil {
		t.Fatal(err)
	}
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: source.Project, Goal: source.Goal, CommandID: "fresh-reserved-review"})
	if err != nil || claim.Request == nil || claim.Request.WorkUnit != recovered.WorkUnit {
		t.Fatal(claim, err)
	}
	if claim.Request.Integration == nil || !claim.Request.Integration.Reserved || !reflect.DeepEqual(claim.Request.Inputs, work.Request.Inputs) {
		t.Fatal("reserved Review lost original candidate/Gate inputs", claim.Request)
	}
}
