package flow

import (
	"context"
	"database/sql"
	"reflect"
	"testing"
)

func TestReviewerProviderStartSeparatesOldReservedRound(t *testing.T) {
	for _, scenario := range []string{"held", "released", "other-stop", "provider-not-ready"} {
		t.Run(scenario, func(t *testing.T) {
			r, stopped := integrationReviewFixture(t)
			var original ExecutionRequest
			err := r.store.write(t.Context(), func(tx *sql.Tx) error {
				var err error
				original, _, err = r.store.settlementRun(t.Context(), tx, stopped)
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			stopped.Class, stopped.Outcome, stopped.Reason = "parked", "", "cancelled"
			stopped.Outputs, stopped.ReviewIntegration, stopped.Checkpoint = nil, nil, []byte(`{}`)
			if scenario == "other-stop" {
				stopped.Reason = ""
			}
			if _, err := r.Settle(t.Context(), stopped); err != nil {
				t.Fatal(err)
			}
			queue, err := r.QueryIntegrationQueue(t.Context(), "repo/main")
			if err != nil || len(queue) != 1 {
				t.Fatal(queue, err)
			}
			if scenario == "released" {
				_, err = r.SettleIntegrationReservation(t.Context(), SettleIntegrationReservationCommand{Project: original.Project, CommandID: "release-review", SourceRun: original.RunID, Reservation: queue[0].Identity, ExpectedWorkflowRun: original.WorkflowRun})
				if err != nil {
					t.Fatal(err)
				}
			}
			queue, err = r.QueryIntegrationQueue(t.Context(), "repo/main")
			if err != nil {
				t.Fatal(err)
			}
			start, err := r.StartExecution(t.Context(), ownerWakeCaller(original), providerStartCommand(t, r, original, "start-review", scenario != "provider-not-ready"))
			if err != nil || len(start.Workflows) != 1 || start.Workflows[0].WorkflowRun == original.WorkflowRun || len(start.Sources) != 0 || len(start.Paths) != 0 {
				t.Fatal("Start retained Review execution", start, err)
			}
			assertReviewerWakeClaim(t, r, original, queue)
		})
	}
}

func assertReviewerWakeClaim(t *testing.T, r Root, old ExecutionRequest, queue []IntegrationEntry) {
	t.Helper()
	next, err := r.Claim(context.Background(), ClaimCommand{Project: old.Project, Goal: old.Goal, CommandID: "continued-review"})
	if err != nil || next.Request == nil {
		t.Fatal(next, err)
	}
	q := next.Request
	if q.ContinuationRun != "" || q.WorkUnit == old.WorkUnit || q.WorkflowRun == old.WorkflowRun || len(q.Inputs) != 0 || q.Integration != nil || q.AccountingSourceRun != "" {
		t.Fatal("new workflow reused Review inputs or reservation", q)
	}
	after, err := r.QueryIntegrationQueue(t.Context(), "repo/main")
	if err != nil || !reflect.DeepEqual(queue, after) {
		t.Fatal("route recovery changed reservation", after, err)
	}
}
