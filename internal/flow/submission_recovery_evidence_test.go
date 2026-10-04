package flow

import (
	"crypto/sha256"
	"database/sql"
	"testing"
)

func submissionRecoveredClaim(t *testing.T) (Root, ExecutionRequest, ExecutionRequest) {
	t.Helper()
	r, _, source := unsealedSubmissionContinuationFixture(t, "", submissionEvidenceRetryPolicy)
	requestOwnerStart(t, r, source, "fresh-after-unsealed-submission")
	return r, claimFreshSubmissionFixture(t, r, source), source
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

func claimFreshSubmissionFixture(t *testing.T, r Root, source ExecutionRequest) ExecutionRequest {
	t.Helper()
	seedWork := currentFixtureWork(t, r, source, "seed")
	seed := claimOperation(t, r, ClaimCommand{Project: source.Project, Goal: source.Goal, CommandID: "fresh-seed-" + string(seedWork)})
	assertFixtureAuthoredWork(t, r, seed, "seed")
	m, err := r.ReadClaimMaterial(t.Context(), seed)
	if err != nil {
		t.Fatal(err)
	}
	result := successResult(seed)
	result.CommandID, result.ResultID = "fresh-seed-result-"+seed.RunID, "fresh-seed-result-"+seed.RunID
	result.Outputs = nil
	for _, p := range m.WorkUnit.Outputs {
		raw := []byte("fresh seed")
		result.Outputs = append(result.Outputs, ArtifactOutput{Port: p.Name, Type: p.Type, Payload: raw, Digest: sha256.Sum256(raw)})
	}
	if _, err = r.Settle(t.Context(), result); err != nil {
		t.Fatal(err)
	}
	work := currentFixtureWork(t, r, source, "B")
	return claimOperation(t, r, ClaimCommand{Project: source.Project, Goal: source.Goal, CommandID: "fresh-implementation-" + string(work), ReplayClass: ReplaySideEffectFree, Resources: map[WorkID]ExecutionResources{work: {WritePaths: []string{t.TempDir()}, OperationKeys: []string{"fresh-repository-" + string(work)}}}})
}
func assertFreshSubmissionIdentity(t *testing.T, r Root, q, source ExecutionRequest) {
	t.Helper()
	if q.WorkflowRun == source.WorkflowRun || q.WorkUnit == source.WorkUnit || q.RunID == source.RunID || q.ContinuationRun != "" || q.AccountingSourceRun != "" || q.WorkspaceSourceRun != "" || q.ContextSourceRun != "" || len(q.Checkpoint) != 0 {
		t.Fatal("old execution inherited", q)
	}
	assertNoBorrowedSubmissionEvidence(t, r, q)
}
func assertNoBorrowedSubmissionEvidence(t *testing.T, r Root, q ExecutionRequest) {
	t.Helper()
	m, err := r.ReadClaimMaterial(t.Context(), q)
	if err != nil || m.SubmissionRecovery != nil || q.FreshRecovery != nil {
		t.Fatal("old submission authority borrowed", m.SubmissionRecovery, err)
	}
	for _, input := range m.Inputs {
		var workflow string
		if err := r.store.db.QueryRow("SELECT workflow_id FROM flow_execution_records WHERE project=? AND id=?", q.Project, input.Binding.ProducerRun).Scan(&workflow); err != nil || workflow != q.WorkflowRun {
			t.Fatal("old accepted producer borrowed", workflow, err)
		}
	}
}
func TestSubmissionFreshStartRetryKeepsOnlyCurrentAllowance(t *testing.T) {
	r, q, source := submissionRecoveredClaim(t)
	assertFreshSubmissionIdentity(t, r, q, source)
	stop := successResult(q)
	stop.CommandID, stop.ResultID = "checkpoint-stop", "checkpoint-stop"
	stop.Class, stop.Reason, stop.Outputs, stop.Outcome = "parked", "waiting", nil, ""
	stop.Checkpoint = []byte("current checkpoint")
	if _, err := r.Settle(t.Context(), stop); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ResumeParked(t.Context(), ResumeParkedCommand{Project: q.Project, CommandID: "resume-current", ExpectedRun: q.RunID}); err != nil {
		t.Fatal(err)
	}
	next := claimOperation(t, r, ClaimCommand{Project: q.Project, Goal: q.Goal, CommandID: "continue-current", ReplayClass: ReplaySideEffectFree})
	if next.WorkUnit != q.WorkUnit || next.WorkflowRun != q.WorkflowRun || next.ContinuationRun != q.RunID || next.BudgetReference != q.BudgetReference {
		t.Fatal("same Start lineage lost", next)
	}
	assertNoBorrowedSubmissionEvidence(t, r, next)
	retry := successResult(next)
	retry.CommandID, retry.ResultID = "retry-current", "retry-current"
	retry.Class, retry.Outcome, retry.Outputs = "retryable_failure", "", nil
	retry.ReplayClass = ReplaySideEffectFree
	if _, err := r.Settle(t.Context(), retry); err != nil {
		t.Fatal(err)
	}
	again := claimOperation(t, r, ClaimCommand{Project: q.Project, Goal: q.Goal, CommandID: "retried-current", ReplayClass: ReplaySideEffectFree})
	if again.WorkUnit != q.WorkUnit || again.BudgetReference != q.BudgetReference {
		t.Fatal(again)
	}
	assertNoBorrowedSubmissionEvidence(t, r, again)
	assertOriginalSubmissionUnknown(t, r, source)
}
func TestSubmissionFreshStartCannotBorrowStaleProof(t *testing.T) {
	r, q, source := submissionRecoveredClaim(t)
	if _, err := r.store.db.Exec("DELETE FROM flow_execution_operation_confirmations WHERE project=? AND run_id=? AND operation_id='seal-submission'", source.Project, source.RunID); err != nil {
		t.Fatal(err)
	}
	assertNoBorrowedSubmissionEvidence(t, r, q)
	assertOriginalSubmissionUnknown(t, r, source)
}
func TestSubmissionRecoveryEvidenceOmitsUnrelatedContinuation(t *testing.T) {
	r, q, source := submissionRecoveredClaim(t)
	err := r.store.write(t.Context(), func(tx *sql.Tx) error {
		for _, other := range []ExecutionRequest{{Project: q.Project, Goal: q.Goal, Task: q.Task, WorkflowRun: q.WorkflowRun, WorkUnit: "unrelated", ContinuationRun: source.RunID}, {Project: q.Project, Goal: q.Goal, Task: q.Task, WorkflowRun: "another-workflow", WorkUnit: q.WorkUnit, ContinuationRun: source.RunID}} {
			e, err := readSubmissionRecoveryLineage(t.Context(), tx, other)
			if err != nil || e != nil {
				t.Fatal(e, err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
