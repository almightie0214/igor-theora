package flow

import (
	"fmt"
	"testing"
)

func TestTaskCompletionNewStartsDoNotRetainUnadmittedAccountingAncestors(t *testing.T) {
	r, source := settlementFixture(t)
	for attempt := range 2 {
		prior, err := r.QueryCurrentWorkflow(t.Context(), source.Project, source.Task)
		if err != nil {
			t.Fatal(err)
		}
		stop := successResult(source)
		stop.CommandID, stop.ResultID = fmt.Sprintf("unadmitted-%d", attempt), fmt.Sprintf("unadmitted-result-%d", attempt)
		stop.Class, stop.Outcome, stop.Outputs, stop.Reason = "fatal_failure", "", nil, "admission_failed"
		if _, err = r.Settle(t.Context(), stop); err != nil {
			t.Fatal(err)
		}
		started := startFreshWorkflowRecovery(t, r, source)
		next := assertFreshWorkflowClaim(t, r, source, prior, started)
		if next.AccountingSourceRun != "" || next.FreshRecovery != nil || next.ContinuationRun != "" {
			t.Fatal("new Start borrowed unadmitted accounting", next)
		}
		source = next
	}
}
