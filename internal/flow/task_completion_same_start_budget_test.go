package flow

import (
	"fmt"
	"reflect"
	"testing"
)

func sameStartRetriedSource(t *testing.T) (Root, ExecutionRequest, []string) {
	t.Helper()
	r := integrationRoot(t)
	b := validBundle()
	b.Tasks[0].Workflow.Units[0].Policy = &RetryPolicy{Revision: 1, MaxRetries: 2, OnExhausted: ExhaustedPark}
	if _, err := r.Publish(t.Context(), PublishCommand{Project: b.Project, CommandID: "retry-source", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, b.Project)
	var source ExecutionRequest
	var runs []string
	for i := 0; i < 3; i++ {
		claim, err := r.Claim(t.Context(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: fmt.Sprintf("attempt-%d", i), ReplayClass: ReplaySideEffectFree})
		if err != nil || claim.Request == nil {
			t.Fatal(claim, err)
		}
		source = *claim.Request
		runs = append(runs, source.RunID)
		result := successResult(source)
		result.CommandID, result.ResultID = fmt.Sprintf("failed-%d", i), fmt.Sprintf("failed-%d", i)
		result.Class, result.Outcome, result.Outputs, result.ReplayClass = "retryable_failure", "", nil, ReplaySideEffectFree
		if i == 2 {
			result.Class = "fatal_failure"
		}
		if _, err = r.Settle(t.Context(), result); err != nil {
			t.Fatal(err)
		}
	}
	return r, source, runs
}

func TestSameStartCompletionPreservesSpentRetryAndAccounting(t *testing.T) {
	r, q, runs := sameStartRetriedSource(t)
	command := currentCompletionCommandFixture(t, r, q)
	out, err := r.RecoverTaskCompletion(t.Context(), command)
	if err != nil {
		t.Fatal(err)
	}
	assertSameStartRecoveryAccounting(t, out, q, runs)
	assertSameStartRetryCount(t, r, q.Project, out.WorkflowRun, out.WorkUnit, 2)
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: q.Project, Goal: q.Goal, CommandID: "replacement-at-spent-limit", ReplayClass: ReplaySideEffectFree})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	if !reflect.DeepEqual(claim.Request.FreshRecovery, &out.Recovery) {
		t.Fatal("claim dropped accumulated accounting", claim)
	}
	result := successResult(*claim.Request)
	result.CommandID, result.ResultID, result.Class, result.Outcome, result.Outputs, result.ReplayClass = "replacement-failure", "replacement-failure", "retryable_failure", "", nil, ReplaySideEffectFree
	if _, err = r.Settle(t.Context(), result); err != nil {
		t.Fatal(err)
	}
	next, err := r.Claim(t.Context(), ClaimCommand{Project: q.Project, Goal: q.Goal, CommandID: "no-replenished-retry"})
	if err != nil || next.Request != nil {
		t.Fatal("replacement replenished retry allowance", next, err)
	}
	assertSameStartRetryCount(t, r, q.Project, out.WorkflowRun, out.WorkUnit, 2)
}

func assertSameStartRecoveryAccounting(t *testing.T, out TaskCompletionRecoveryReceipt, q ExecutionRequest, runs []string) {
	t.Helper()
	if out.WorkflowRun != q.WorkflowRun || len(out.Recovery.Sources) != 1 || out.Recovery.Sources[0].WorkUnit != string(q.WorkUnit) {
		t.Fatal("same Start accounting owner changed", out)
	}
	retained := out.Recovery.Sources[0].Runs
	if len(retained) != len(runs) {
		t.Fatal("recovery dropped spent runs", retained, runs)
	}
	for _, run := range runs {
		found := false
		for _, saved := range retained {
			if saved == run {
				found = true
			}
		}
		if !found {
			t.Fatal("spent run missing", run)
		}
	}
}

func assertSameStartRetryCount(t *testing.T, r Root, project ProjectKey, workflow string, work WorkID, want int) {
	t.Helper()
	var count int
	if err := r.store.db.QueryRow("SELECT retry_count FROM flow_work_progress WHERE project=? AND workflow_id=? AND id=?", project, workflow, work).Scan(&count); err != nil || count != want {
		t.Fatal("retry accounting changed", count, want, err)
	}
}
