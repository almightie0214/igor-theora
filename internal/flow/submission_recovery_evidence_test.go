package flow

import (
	"database/sql"
	"errors"
	"testing"
)

func submissionRecoveredClaim(t *testing.T) (Root, ExecutionRequest, ExecutionRequest) {
	t.Helper()
	r, command, source := unsealedSubmissionContinuationFixture(t, "", submissionEvidenceRetryPolicy)
	if _, err := r.RecoverTaskCompletion(t.Context(), command); err != nil {
		t.Fatal(err)
	}
	q := claimOperation(t, r, ClaimCommand{Project: source.Project, Goal: source.Goal, CommandID: "evidence-claim", ReplayClass: ReplaySideEffectFree, Resources: map[WorkID]ExecutionResources{source.WorkUnit: source.Resources}})
	return r, q, source
}

func submissionEvidenceRetryPolicy(b *GoalBundle) {
	g := &b.Tasks[0].Workflow
	for i := range g.Development.Executors {
		if g.Development.Executors[i].Stage == DevelopmentImplement {
			g.Development.Executors[i].Policy.MaxRetries = 1
		}
	}
	for i := range g.Units {
		if g.Units[i].ID == "B" {
			g.Units[i].Policy.MaxRetries = 1
		}
	}
}

func assertSubmissionRecoveryEvidence(t *testing.T, r Root, q, source ExecutionRequest) *SubmissionRecoveryEvidence {
	t.Helper()
	m, err := r.ReadClaimMaterial(t.Context(), q)
	if err != nil || m.SubmissionRecovery == nil {
		t.Fatal("authenticated claim lost submission recovery", err)
	}
	e := m.SubmissionRecovery
	if e.SourceRun != source.RunID || e.ResultDigest == ([32]byte{}) || e.ContinuationReceipt == ([32]byte{}) || e.NotStartedReceipt == ([32]byte{}) {
		t.Fatal("incomplete submission owner evidence", e)
	}
	return e
}

func TestSubmissionRecoveryEvidenceFollowsContinuationAndRetry(t *testing.T) {
	r, q, source := submissionRecoveredClaim(t)
	want := *assertSubmissionRecoveryEvidence(t, r, q, source)
	stop := successResult(q)
	stop.CommandID, stop.ResultID = "checkpoint-stop", "checkpoint-stop"
	stop.Class, stop.Reason, stop.Outputs, stop.Outcome = "parked", "waiting", nil, ""
	stop.Checkpoint = []byte("retained subsequent checkpoint")
	if _, err := r.Settle(t.Context(), stop); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ResumeParked(t.Context(), ResumeParkedCommand{Project: q.Project, CommandID: "checkpoint-resume", ExpectedRun: q.RunID}); err != nil {
		t.Fatal(err)
	}
	next := claimOperation(t, r, ClaimCommand{Project: q.Project, Goal: q.Goal, CommandID: "continued-evidence", ReplayClass: ReplaySideEffectFree})
	if actual := *assertSubmissionRecoveryEvidence(t, r, next, source); actual != want {
		t.Fatal("transitive owner evidence changed", actual, want)
	}
	retry := successResult(next)
	retry.CommandID, retry.ResultID = "retry-evidence", "retry-evidence"
	retry.Class, retry.Outputs, retry.Outcome = "retryable_failure", nil, ""
	retry.ReplayClass = ReplaySideEffectFree
	if _, err := r.Settle(t.Context(), retry); err != nil {
		t.Fatal(err)
	}
	again := claimOperation(t, r, ClaimCommand{Project: q.Project, Goal: q.Goal, CommandID: "retried-evidence", ReplayClass: ReplaySideEffectFree})
	if actual := *assertSubmissionRecoveryEvidence(t, r, again, source); actual != want {
		t.Fatal("retry lost original owner evidence", actual, want)
	}
}

func TestSubmissionRecoveryEvidenceRejectsStaleProof(t *testing.T) {
	r, q, _ := submissionRecoveredClaim(t)
	if _, err := r.store.db.Exec(`DELETE FROM flow_execution_operation_confirmations WHERE project=? AND run_id=? AND operation_id='seal-submission'`, q.Project, q.ContinuationRun); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ReadClaimMaterial(t.Context(), q); !errors.Is(err, ErrIntegrationReconciliationRequired) {
		t.Fatal("missing original owner proof accepted", err)
	}
}

func TestSubmissionRecoveryEvidenceOmitsUnrelatedContinuation(t *testing.T) {
	r, q, source := submissionRecoveredClaim(t)
	err := r.store.write(t.Context(), func(tx *sql.Tx) error {
		for _, other := range []ExecutionRequest{{Project: q.Project, Goal: q.Goal, Task: q.Task, WorkflowRun: q.WorkflowRun, WorkUnit: "unrelated", ContinuationRun: source.RunID}, {Project: q.Project, Goal: q.Goal, Task: q.Task, WorkflowRun: "another-workflow", WorkUnit: q.WorkUnit, ContinuationRun: source.RunID}} {
			e, err := readSubmissionRecoveryLineage(t.Context(), tx, other)
			if err != nil || e != nil {
				t.Fatal("unrelated continuation received submission authority", e, err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
