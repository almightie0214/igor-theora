package flow

import (
	"database/sql"
	"fmt"
	"reflect"
	"testing"
)

func TestIntegrationOldReservationReleaseAfterNewStart(t *testing.T) {
	r, result := integrationReviewFixture(t)
	var q ExecutionRequest
	if err := r.store.write(t.Context(), func(tx *sql.Tx) error {
		var err error
		q, _, err = r.store.settlementRun(t.Context(), tx, result)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	result.Class, result.Outcome, result.Reason = "parked", "", "cancelled"
	result.Outputs, result.ReviewIntegration = nil, nil
	if _, err := r.Settle(t.Context(), result); err != nil {
		t.Fatal(err)
	}
	queue, err := r.QueryIntegrationQueue(t.Context(), q.Integration.IntegrationGitTargetKey)
	if err != nil || len(queue) != 1 {
		t.Fatal(queue, err)
	}
	start := requestOwnerStart(t, r, q, "start-after-old-review")
	before := integrationCurrentTaskEvidence(t, r, q.Project, q.Task)
	c := SettleIntegrationReservationCommand{Project: q.Project, CommandID: "release-old-round", Reservation: queue[0].Identity, SourceRun: q.RunID, ExpectedWorkflowRun: q.WorkflowRun}
	bad := c
	bad.ExpectedWorkflowRun = start.Workflows[0].WorkflowRun
	if _, err := r.SettleIntegrationReservation(t.Context(), bad); err == nil {
		t.Fatal("new workflow authorized old release")
	}
	out := automaticConflictRelease(t, r, c)
	c.CommandID = fmt.Sprintf("retired-integration-%x", commandDigest("retired_integration", SettleIntegrationReservationCommand{Project: c.Project, Reservation: c.Reservation, SourceRun: c.SourceRun, ExpectedWorkflowRun: c.ExpectedWorkflowRun}))
	if replay, err := r.SettleIntegrationReservation(t.Context(), c); err != nil || !reflect.DeepEqual(replay, out) {
		t.Fatal(replay, err)
	}
	if after := integrationCurrentTaskEvidence(t, r, q.Project, q.Task); after != before {
		t.Fatal("old release changed new Task", before, after)
	}
}

func TestIntegrationOldIntentConfirmationAfterNewStart(t *testing.T) {
	r, c := confirmationFixture(t)
	i, err := r.QueryIntegrationIntent(t.Context(), c.Project, c.Evidence.Intent)
	if err != nil {
		t.Fatal(err)
	}
	target := ExecutionTarget{Project: c.Project, Goal: i.Request.Goal, Task: i.Request.Task}
	if _, err = r.StopExecution(t.Context(), ownerWakeCaller(i.Request), StopExecutionCommand{Target: target, CommandID: "stop-old-publication", Reason: "new start"}); err != nil {
		t.Fatal(err)
	}
	start := requestOwnerStart(t, r, i.Request, "start-after-old-intent")
	assertIntegrationReservationReleased(t, r, c.Evidence.Reservation)
	if start.Workflows[0].WorkflowRun == i.Request.WorkflowRun {
		t.Fatal(start)
	}
	before := integrationCurrentTaskEvidence(t, r, c.Project, i.Request.Task)
	for _, kind := range []string{"head", "identity"} {
		bad := c
		bad.CommandID = "bad-" + kind
		if kind == "head" {
			bad.Evidence.ObservedHead = ""
		} else {
			bad.Evidence.RunID = "wrong-run"
		}
		if _, err = r.ConfirmIntegration(t.Context(), bad); err == nil {
			t.Fatal("invalid old confirmation accepted", kind)
		}
	}
	out, err := r.ConfirmIntegration(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	if replay, err := r.ConfirmIntegration(t.Context(), c); err != nil || !reflect.DeepEqual(replay, out) {
		t.Fatal(replay, err)
	}
	after, err := r.QueryIntegrationIntent(t.Context(), c.Project, c.Evidence.Intent)
	if err != nil || after.State != "ref_confirmed" {
		t.Fatal(after, err)
	}
	if current := integrationCurrentTaskEvidence(t, r, c.Project, i.Request.Task); current != before {
		t.Fatal("old confirmation accepted into new Task", before, current)
	}
}

func integrationCurrentTaskEvidence(t *testing.T, r Root, project ProjectKey, task TaskID) string {
	t.Helper()
	var raw string
	err := r.store.db.QueryRow(`SELECT json_array(t.state,t.workflow_id,CAST(w.specification AS TEXT),w.last_checkpoint,(SELECT json_group_array(json_array(p.id,p.state,p.accepted_run_id)) FROM flow_work_progress p WHERE p.project=t.project AND p.workflow_id=t.workflow_id)) FROM flow_tasks t JOIN flow_workflows w ON w.project=t.project AND w.id=t.workflow_id WHERE t.project=? AND t.id=?`, project, task).Scan(&raw)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestIntegrationOldObservedCancellationReleasesReservation(t *testing.T) {
	r, result := integrationReviewFixture(t)
	var q ExecutionRequest
	if err := r.store.write(t.Context(), func(tx *sql.Tx) error {
		var err error
		q, _, err = r.store.settlementRun(t.Context(), tx, result)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	target := ExecutionTarget{Project: q.Project, Goal: q.Goal, Task: q.Task}
	if _, err := r.StopExecution(t.Context(), ownerWakeCaller(q), StopExecutionCommand{Target: target, CommandID: "stop-before-observation", Reason: "new start"}); err != nil {
		t.Fatal(err)
	}
	requestOwnerStart(t, r, q, "start-before-late-cancellation")
	assertIntegrationReservationReleased(t, r, q.Integration.Identity)
	before := integrationCurrentTaskEvidence(t, r, q.Project, q.Task)
	result.Class, result.Outcome, result.Reason = "parked", "", "cancelled"
	result.Outputs, result.ReviewIntegration = nil, nil
	if _, err := r.ObserveExecution(t.Context(), result); err != nil {
		t.Fatal(err)
	}
	out := automaticConflictRelease(t, r, SettleIntegrationReservationCommand{Reservation: q.Integration.Identity, SourceRun: q.RunID})
	if !out.Released {
		t.Fatal(out)
	}
	if after := integrationCurrentTaskEvidence(t, r, q.Project, q.Task); after != before {
		t.Fatal("old observation mutated new workflow", before, after)
	}
	var accepted int
	if err := r.store.db.QueryRow(`SELECT count(*) FROM flow_work_results WHERE project=? AND execution_id=?`, q.Project, q.RunID).Scan(&accepted); err != nil || accepted != 0 {
		t.Fatal("observation became business acceptance", accepted, err)
	}
}

func assertIntegrationReservationHeld(t *testing.T, r Root, reservation string) {
	t.Helper()
	var held bool
	if err := r.store.db.QueryRow(`SELECT reserved FROM flow_integration_queue WHERE identity=?`, reservation).Scan(&held); err != nil || !held {
		t.Fatal("unresolved old reservation released", held, err)
	}
}

func TestIntegrationOldJoinedUnknownCancellationReleasesReservation(t *testing.T) {
	r, result := integrationReviewFixture(t)
	var q ExecutionRequest
	if err := r.store.write(t.Context(), func(tx *sql.Tx) error {
		var err error
		q, _, err = r.store.settlementRun(t.Context(), tx, result)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	result.Class, result.Outcome, result.Reason, result.EffectState = "parked", "", "cancelled", "unknown"
	result.Outputs, result.ReviewIntegration = nil, nil
	if _, err := r.Settle(t.Context(), result); err != nil {
		t.Fatal(err)
	}
	requestOwnerStart(t, r, q, "start-with-unknown-old-effect")
	assertIntegrationReservationReleased(t, r, q.Integration.Identity)
	var releases int
	if err := r.store.db.QueryRow(`SELECT count(*) FROM flow_integration_releases WHERE reservation=?`, q.Integration.Identity).Scan(&releases); err != nil || releases != 1 {
		t.Fatal("joined unknown effect did not release its old reservation", releases, err)
	}
}

func assertIntegrationReservationReleased(t *testing.T, r Root, reservation string) {
	t.Helper()
	var held bool
	if err := r.store.db.QueryRow(`SELECT reserved FROM flow_integration_queue WHERE identity=?`, reservation).Scan(&held); err != nil || held {
		t.Fatal("ended old reservation retained occupancy", held, err)
	}
}
