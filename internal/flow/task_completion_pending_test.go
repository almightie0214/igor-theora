package flow

import (
	"errors"
	"reflect"
	"testing"
)

func TestTaskCompletionRecoversAlreadyResumedSource(t *testing.T) {
	for _, continuation := range []bool{true, false} {
		t.Run(map[bool]string{true: "continuation", false: "fresh"}[continuation], func(t *testing.T) {
			r, c, analysis := taskCompletionRestartAnalysisFixture(t, "budget_exhausted")
			resume, err := r.ResumeParked(t.Context(), ResumeParkedCommand{Project: c.Project, CommandID: "prior-resume", ExpectedRun: c.SourceRun, BudgetReference: "existing-authority"})
			if err != nil {
				t.Fatal(err)
			}
			c.OwnerEvidence.ContinuationReady = continuation
			assertTaskCompletionPendingProjection(t, r, c, analysis)
			before, err := r.QueryTaskCompletionLineage(t.Context(), c.Project, c.Goal, c.Task)
			if err != nil {
				t.Fatal(err)
			}
			out, err := r.RecoverTaskCompletion(t.Context(), c)
			if err != nil || out.Continued != continuation {
				t.Fatal("already resumed source could not recover", out, err)
			}
			after, err := r.QueryTaskCompletionLineage(t.Context(), c.Project, c.Goal, c.Task)
			if err != nil || !reflect.DeepEqual(before.Runs, after.Runs) {
				t.Fatal("original outcomes changed", after, err)
			}
			assertTaskCompletionPendingProjection(t, r, c, analysis, continuation)
			assertResumedTaskCompletionClaim(t, r, c, out, resume)
		})
	}
}

func assertTaskCompletionPendingProjection(t *testing.T, r Root, c TaskCompletionRecoveryCommand, analysis WorkID, recovered ...bool) {
	t.Helper()
	expected := map[WorkID]WorkState{c.SourceWork: WorkPending, analysis: WorkParked}
	if len(recovered) > 0 {
		expected[analysis] = WorkSkipped
		if !recovered[0] {
			expected[c.SourceWork] = WorkSkipped
		}
	}
	for node, want := range expected {
		var state WorkState
		if err := r.store.db.QueryRow(`SELECT state FROM flow_work_progress WHERE project=? AND workflow_id=? AND id=?`, c.Project, c.ExpectedWorkflowRun, node).Scan(&state); err != nil || state != want {
			t.Fatal("prior projection changed", node, state, err)
		}
	}
	var state string
	if err := r.store.db.QueryRow(`SELECT state FROM flow_execution_records WHERE project=? AND id=?`, c.Project, c.SourceRun).Scan(&state); err != nil || state != "suspended" {
		t.Fatal("original source is not suspended", state, err)
	}
}

func assertResumedTaskCompletionClaim(t *testing.T, r Root, c TaskCompletionRecoveryCommand, out TaskCompletionRecoveryReceipt, resume ResumeReceipt) {
	t.Helper()
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "recovered-pending"})
	if err != nil || claim.Request == nil || claim.Request.WorkUnit != out.WorkUnit {
		t.Fatal(claim, err)
	}
	if out.Continued {
		q := claim.Request
		if q.WorkUnit != c.SourceWork || q.ContinuationRun != c.SourceRun || q.BudgetReference != resume.BudgetReference || len(q.Checkpoint) == 0 || q.FreshRecovery != nil {
			t.Fatal("prior continuation authority lost", q)
		}
	} else {
		assertFreshRestartProvenance(t, r, c, out, *claim.Request)
	}
}

func TestTaskCompletionRejectsUnprovenPendingSource(t *testing.T) {
	for name, query := range map[string]string{
		"missing-resume":   `UPDATE flow_work_progress SET state='pending' WHERE project=? AND (workflow_id,id) IN (SELECT workflow_id,work_unit FROM flow_execution_records WHERE id=?)`,
		"different-resume": `INSERT INTO flow_events(project,entity_id,run_id,evidence) SELECT project,work_unit,id,'{"Resumed":true,"RunID":"different-run","BudgetReference":""}' FROM flow_execution_records WHERE project=? AND id=?`,
		"active-run":       `INSERT INTO flow_claims SELECT project,id,epoch,claim_token,'active',30000000000,'' FROM flow_executions WHERE project=? AND id=?`,
		"unsettled-source": `UPDATE flow_execution_observations SET result=json_set(result,'$.EffectState','unknown') WHERE project=? AND run_id=?`,
		"budget-approval":  `UPDATE flow_execution_observations SET result=json_set(result,'$.Class','budget_exhausted','$.BudgetEvidence','existing-authority') WHERE project=? AND run_id=?`,
	} {
		t.Run(name, func(t *testing.T) {
			for _, continuation := range []bool{true, false} {
				r, c, _ := taskCompletionRestartAnalysisFixture(t, "budget_exhausted")
				if name != "missing-resume" {
					if _, err := r.ResumeParked(t.Context(), ResumeParkedCommand{Project: c.Project, CommandID: "prior-resume", ExpectedRun: c.SourceRun, BudgetReference: "existing-authority"}); err != nil {
						t.Fatal(err)
					}
				}
				if name == "unsettled-source" || name == "budget-approval" {
					allowNativeObservationCorruption(t, r)
				}
				if _, err := r.store.db.Exec(query, c.Project, c.SourceRun); err != nil {
					t.Fatal(err)
				}
				c.OwnerEvidence.ContinuationReady = continuation
				before := developmentCounts(t, r)
				if _, err := r.RecoverTaskCompletion(t.Context(), c); !errors.Is(err, ErrResumeDenied) {
					t.Fatal("unproven pending source recovered", continuation, err)
				}
				if !reflect.DeepEqual(before, developmentCounts(t, r)) {
					t.Fatal("rejected recovery changed history")
				}
			}
		})
	}
}
