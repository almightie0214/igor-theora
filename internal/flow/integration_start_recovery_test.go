package flow

import (
	"reflect"
	"testing"
)

func TestIntegrationNewStartPreservesPendingIntentWithoutOldRetryAuthority(t *testing.T) {
	for _, reserved := range []bool{false, true} {
		t.Run(map[bool]string{false: "before-operation", true: "lost-operation-response"}[reserved], func(t *testing.T) {
			r, intent := integrationRetryFixture(t, reserved)
			q := intent.Request
			before, err := r.QueryIntegrationIntent(t.Context(), q.Project, intent.Identity)
			if err != nil {
				t.Fatal(err)
			}
			start := startFreshWorkflowRecovery(t, r, q)
			if start.Workflows[0].WorkflowRun == q.WorkflowRun {
				t.Fatal("new Start retained old workflow")
			}
			after, err := r.QueryIntegrationIntent(t.Context(), q.Project, intent.Identity)
			if err != nil || !reflect.DeepEqual(before, after) {
				t.Fatal("Start changed unresolved publication", before, after, err)
			}
			assertIntegrationReservationReleased(t, r, intent.Reservation)
			if _, err = r.PrepareIntegrationRetry(t.Context(), intent); err == nil {
				t.Fatal("new Start authorized old publication dispatch")
			}
			after, err = r.QueryIntegrationIntent(t.Context(), q.Project, intent.Identity)
			if err != nil || !reflect.DeepEqual(before, after) {
				t.Fatal("rejected retry changed original intent", after, err)
			}
		})
	}
}
