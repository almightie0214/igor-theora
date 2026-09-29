package flow

import (
	"bytes"
	"database/sql"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func integrationRetryFixture(t *testing.T, reserve bool) (Root, IntegrationIntent) {
	t.Helper()
	r, ready := integrationReadinessFixture(t, reviewFixtureBinding())
	q := claimOperation(t, r, ClaimCommand{Project: ready.Project, Goal: ready.Goal, CommandID: "retry-publish-claim", Resources: map[WorkID]ExecutionResources{
		ready.WorkUnit: {OperationKeys: []string{"source-repository"}, EffectKeys: []string{ready.Candidate.IntegrationGitTargetKey}},
	}})
	a, err := r.AdmitIntegration(t.Context(), AdmitIntegrationCommand{Request: q, CommandID: "retry-intent", Candidate: ready.Candidate})
	if err != nil {
		t.Fatal(err)
	}
	if reserve {
		if acquired, err := r.ReserveExecutionOperation(t.Context(), q, "publish", "source-repository"); !acquired || err != nil {
			t.Fatal(acquired, err)
		}
		if err := r.SettleExecutionOperation(t.Context(), q, "publish", false); err != nil {
			t.Fatal(err)
		}
	}
	result := SettleCommand{Project: q.Project, CommandID: "lost-publish", ResultID: "lost-publish", RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken, Class: "effect_unknown", EffectState: "unknown", ReplayClass: ReplayUnknown}
	if _, err := r.Settle(t.Context(), result); err != nil {
		t.Fatal(err)
	}
	return r, a.Intent
}

func TestIntegrationRetryUsesCurrentAuthorityAndOriginalIntent(t *testing.T) {
	r, i := integrationRetryFixture(t, true)
	if err := r.ValidateIntegrationRetry(t.Context(), i); err != nil {
		t.Fatal(err)
	}
	forged := i
	forged.Candidate.Binding.Tree = strings.Repeat("f", 40)
	if err := r.ValidateIntegrationRetry(t.Context(), forged); !errors.Is(err, ErrStaleRun) {
		t.Fatal(err)
	}
	if err := r.store.write(t.Context(), func(tx *sql.Tx) error {
		scope, _, err := currentExecutionScope(t.Context(), tx, i.Request.Project)
		if err != nil {
			return err
		}
		return deactivateExecutionScope(t.Context(), tx, scope, "test-end")
	}); err != nil {
		t.Fatal(err)
	}
	if err := r.ValidateIntegrationRetry(t.Context(), i); !errors.Is(err, ErrExecutionResumeBlocked) {
		t.Fatal("query intent granted authority after scope ended", err)
	}
}

func TestIntegrationRefConflictCreatesFreshCandidatePreservingResult(t *testing.T) {
	r, i := integrationRetryFixture(t, true)
	q := i.Request
	var before []byte
	if err := r.store.db.QueryRow(`SELECT result FROM flow_execution_records WHERE project=? AND id=?`, q.Project, q.RunID).Scan(&before); err != nil {
		t.Fatal(err)
	}
	c := ConfirmIntegrationCommand{Project: q.Project, CommandID: "foreign-ref", Evidence: IntegrationConfirmationEvidence{Intent: i.Identity, Reservation: i.Reservation, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken, Binding: i.Candidate.Binding, IntegrationGitTargetKey: i.Candidate.IntegrationGitTargetKey, IntegrationBranchRef: i.Candidate.IntegrationBranchRef, ObservedHead: strings.Repeat("e", 40)}}
	out, err := r.ReconcileIntegrationConflict(t.Context(), c)
	if err != nil || out.Expansion == nil {
		t.Fatal(out, err)
	}
	replay, err := r.ReconcileIntegrationConflict(t.Context(), c)
	if err != nil || !reflect.DeepEqual(out, replay) {
		t.Fatal(replay, err)
	}
	assertHeadChangeRevision(t, r, i, *out.Expansion)
	var after, evidence []byte
	if err := r.store.db.QueryRow(`SELECT result FROM flow_execution_records WHERE project=? AND id=?`, q.Project, q.RunID).Scan(&after); err != nil || !bytes.Equal(before, after) {
		t.Fatal("original result changed", err)
	}
	if err := r.store.db.QueryRow(`SELECT evidence FROM flow_integration_settlements WHERE intent=?`, i.Identity).Scan(&evidence); err != nil {
		t.Fatal(err)
	}
	var retained IntegrationHeadChangeEvidence
	if err := decodeReviewJSON(evidence, &retained); err != nil || retained.NotStarted || retained.ObservedHead != c.Evidence.ObservedHead {
		t.Fatal("observation forged original NotStarted", retained, err)
	}
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: q.Project, Goal: q.Goal, CommandID: "new-candidate"})
	if err != nil || claim.Request == nil || claim.Request.WorkUnit != out.Expansion.AddUnits[0].ID {
		t.Fatal("fresh preparation not admitted", claim, err)
	}
}

func TestIntegrationRetryRecoversIntentBeforeOperationReservation(t *testing.T) {
	r, i := integrationRetryFixture(t, false)
	for range 2 {
		source, err := r.PrepareIntegrationRetry(t.Context(), i)
		if err != nil || source.Operation.ID != "publish" || source.Operation.State != "unknown" || !reflect.DeepEqual(source.Request, i.Request) {
			t.Fatal(source, err)
		}
	}
	if err := r.ValidateIntegrationRetry(t.Context(), i); err != nil {
		t.Fatal(err)
	}
	q := i.Request
	c := ConfirmIntegrationCommand{Project: q.Project, CommandID: "retry-confirmed", PublishJoined: true, Evidence: IntegrationConfirmationEvidence{Intent: i.Identity, Reservation: i.Reservation, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken, Binding: i.Candidate.Binding, IntegrationGitTargetKey: i.Candidate.IntegrationGitTargetKey, IntegrationBranchRef: i.Candidate.IntegrationBranchRef, ObservedHead: i.Candidate.Binding.Commit}}
	if _, err := r.ConfirmIntegration(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	assertPublishedCurrentSummary(t, r, q)
	if err := r.store.write(t.Context(), func(tx *sql.Tx) error {
		checkpoint, err := loadAttemptCompletion(t.Context(), tx, q.Project, q.RunID)
		if err != nil || checkpoint == nil || checkpoint.Commit != i.Candidate.Binding.Commit || checkpoint.Tree != i.Candidate.Binding.Tree {
			t.Fatal("publication checkpoint missing exact reviewed candidate", checkpoint, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := r.store.db.QueryRow(`SELECT count(*) FROM flow_execution_operations WHERE project=? AND run_id=? AND operation_id='publish' AND state='settled'`, q.Project, q.RunID).Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
}

func assertPublishedCurrentSummary(t *testing.T, r Root, q ExecutionRequest) {
	t.Helper()
	current, err := r.QueryExecutionTargets(t.Context(), ownerWakeCaller(q), q.Project, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, run := range current.Runs {
		if run.Run == q.RunID {
			if run.Class != "success" || run.EffectState != "settled" {
				t.Fatal("accepted publication left stale current summary", run)
			}
			return
		}
	}
	t.Fatal("publication current Run missing")
}
