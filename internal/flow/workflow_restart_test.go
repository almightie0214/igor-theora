package flow

import (
	"database/sql"
	"reflect"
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
			command := startFreshWorkflowRecovery(t, r, source)
			if command.Stage != stage {
				t.Fatal("recovery selected another stage", command)
			}
			recovered, err := r.RecoverTaskCompletion(t.Context(), command)
			if err != nil || recovered.Stage != stage {
				t.Fatal(recovered, err)
			}
			assertFreshWorkflowClaim(t, r, source, prior, recovered)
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

func startFreshWorkflowRecovery(t *testing.T, r Root, q ExecutionRequest) TaskCompletionRecoveryCommand {
	t.Helper()
	scope := mustExecutionScope(t, r, q.Project)
	if err := r.AbortExecutionStart(t.Context(), q.Project, scope.CommandID, nil); err != nil {
		t.Fatal(err)
	}
	caller := claimFixtureCaller(q.Project)
	preview := mustStartPreview(t, r, caller, ExecutionTarget{Project: q.Project, Goal: q.Goal, Task: q.Task}, StartExact)
	startFromPreview(t, r, caller, preview, "fresh-workflow-start")
	c, err := r.PlanTaskCompletionRecovery(t.Context(), q.Project, q.Goal, q.Task)
	if err != nil {
		t.Fatal(err)
	}
	provenance, err := r.QueryTaskCompletionRecoveryBinding(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	c.OwnerEvidence = &TaskCompletionOwnerEvidence{FreshEligible: true, Sources: provenance.Sources}
	return c
}

func assertFreshWorkflowClaim(t *testing.T, r Root, source ExecutionRequest, prior WorkflowRun, recovered TaskCompletionRecoveryReceipt) {
	t.Helper()
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: source.Project, Goal: source.Goal, CommandID: "claim-fresh-boundary"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	q := *claim.Request
	if q.WorkUnit != recovered.WorkUnit || q.WorkflowRun != prior.ID || q.FreshRecovery == nil || q.ContinuationRun != "" {
		t.Fatal("recovery lost workflow identity, new work, or accounting source", q)
	}
	if q.ContextKey == "" || q.ContextKey == source.ContextKey {
		t.Fatal("fresh work reused the previous context family", q.ContextKey, source.ContextKey)
	}
	if !reflect.DeepEqual(q.Inputs, source.Inputs) {
		t.Fatal("fresh boundary changed retained exact inputs", q.Inputs, source.Inputs)
	}
	if q.SelectedSession != "" || q.ContextSourceRun != "" || q.WorkspaceSourceRun != "" {
		t.Fatal("fresh claim inherited the old Session or workspace", q)
	}
	assertRecoveryWorkSource(t, r, source, q)
	assertWorkflowRecoveryHistory(t, r, source, prior, q)
}

func assertRecoveryWorkSource(t *testing.T, r Root, source, q ExecutionRequest) {
	t.Helper()
	material, err := r.ReadClaimMaterial(t.Context(), q)
	if err != nil || material.WorkUnit.ID == source.WorkUnit || material.WorkUnit.SourceWork != source.WorkUnit {
		t.Fatal("recovery lost registered source work identity", material.WorkUnit, err)
	}
}

func assertWorkflowRecoveryHistory(t *testing.T, r Root, source ExecutionRequest, prior WorkflowRun, q ExecutionRequest) {
	t.Helper()
	current, err := r.QueryCurrentWorkflow(t.Context(), q.Project, q.Task)
	if err != nil || current.ID != prior.ID || current.PreviousCheckpoint != prior.PreviousCheckpoint || current.LastCheckpoint != prior.LastCheckpoint {
		t.Fatal(current, err)
	}
	var count int
	if err = r.store.db.QueryRow(`SELECT count(*) FROM flow_execution_records WHERE project=? AND id=? AND result_id='unrestorable'`, source.Project, source.RunID).Scan(&count); err != nil || count != 1 {
		t.Fatal("fresh work erased historical result", count, err)
	}
}
