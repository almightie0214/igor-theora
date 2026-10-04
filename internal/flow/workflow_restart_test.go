package flow

import (
	"database/sql"
	"testing"
)

func TestWorkflowFreshStartAtReviewFixAndGenericBoundaries(t *testing.T) {
	for _, stage := range []DevelopmentStage{DevelopmentReview, DevelopmentFix, ""} {
		t.Run(string(stage), func(t *testing.T) {
			r, source := freshWorkflowStageFixture(t, stage)
			prior, err := r.QueryCurrentWorkflow(t.Context(), source.Project, source.Task)
			if err != nil {
				t.Fatal(err)
			}
			stop := successResult(source)
			stop.CommandID, stop.ResultID = "unrestorable", "unrestorable"
			stop.Class, stop.Reason, stop.Outcome, stop.Outputs = "fatal_failure", "portable_source_unavailable", "", nil
			if _, err = r.Settle(t.Context(), stop); err != nil {
				t.Fatal(err)
			}
			started := startFreshWorkflowRecovery(t, r, source)
			assertFreshWorkflowClaim(t, r, source, prior, started)
		})
	}
}

func freshWorkflowStageFixture(t *testing.T, stage DevelopmentStage) (Root, ExecutionRequest) {
	t.Helper()
	if stage == "" {
		return settlementFixture(t)
	}
	r, review := startDevelopmentSettlement(t, developmentSettlementBundle())
	if stage == DevelopmentFix {
		settleCorrectionAssignment(t, r, review)
		claim, err := r.Claim(t.Context(), ClaimCommand{Project: review.Project, Goal: "goal-id", CommandID: "fresh-fix"})
		if err != nil || claim.Request == nil {
			t.Fatal(claim, err)
		}
		return r, *claim.Request
	}
	var q ExecutionRequest
	if err := r.store.write(t.Context(), func(tx *sql.Tx) error {
		var err error
		q, _, err = r.store.settlementRun(t.Context(), tx, review)
		if err == nil {
			err = loadWorkflowAttempt(t.Context(), tx, &q)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	q.Epoch, q.ClaimToken = review.Epoch, review.ClaimToken
	return r, q
}

func startFreshWorkflowRecovery(t *testing.T, r Root, q ExecutionRequest) ExecutionStartReceipt {
	t.Helper()
	scope := mustExecutionScope(t, r, q.Project)
	if err := r.AbortExecutionStart(t.Context(), q.Project, scope.CommandID, nil); err != nil {
		t.Fatal(err)
	}
	caller := claimFixtureCaller(q.Project)
	preview := mustStartPreview(t, r, caller, ExecutionTarget{Project: q.Project, Goal: q.Goal, Task: q.Task}, StartExact)
	return startFromPreview(t, r, caller, preview, "fresh-workflow-start-"+q.RunID)
}

func assertFreshWorkflowClaim(t *testing.T, r Root, source ExecutionRequest, prior WorkflowRun, started ExecutionStartReceipt) ExecutionRequest {
	t.Helper()
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: source.Project, Goal: source.Goal, CommandID: "claim-fresh-boundary-" + source.RunID})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	q := *claim.Request
	if len(started.Workflows) != 1 || q.WorkflowRun == prior.ID || q.WorkUnit == source.WorkUnit || q.FreshRecovery != nil || q.ContinuationRun != "" {
		t.Fatal("Start did not register independent work and accounting", q, started)
	}
	if q.ContextKey == "" || q.ContextKey == source.ContextKey {
		t.Fatal("fresh work reused the previous context family", q.ContextKey, source.ContextKey)
	}
	assertNoBorrowedSubmissionEvidence(t, r, q)
	if q.SelectedSession != "" || q.ContextSourceRun != "" || q.WorkspaceSourceRun != "" || q.AccountingSourceRun != "" || len(q.Checkpoint) != 0 {
		t.Fatal("fresh claim inherited the old Session or workspace", q)
	}
	assertRecoveryWorkSource(t, r, source, q)
	assertWorkflowRecoveryHistory(t, r, source, prior, q)
	return q
}

func assertRecoveryWorkSource(t *testing.T, r Root, source, q ExecutionRequest) {
	t.Helper()
	material, err := r.ReadClaimMaterial(t.Context(), q)
	if err != nil || material.WorkUnit.ID == source.WorkUnit || material.WorkUnit.SourceWork != "" || material.WorkUnit.AuthoredWork == "" {
		t.Fatal("Start inherited old work instead of registering authored work", material.WorkUnit, err)
	}
}

func assertWorkflowRecoveryHistory(t *testing.T, r Root, source ExecutionRequest, prior WorkflowRun, q ExecutionRequest) {
	t.Helper()
	current, err := r.QueryCurrentWorkflow(t.Context(), q.Project, q.Task)
	if err != nil || current.ID != q.WorkflowRun || current.ID == prior.ID {
		t.Fatal(current, err)
	}
	var count int
	if err = r.store.db.QueryRow(`SELECT count(*) FROM flow_execution_records WHERE project=? AND id=? AND result_id<>''`, source.Project, source.RunID).Scan(&count); err != nil || count != 1 {
		t.Fatal("fresh work erased historical result", count, err)
	}
}
