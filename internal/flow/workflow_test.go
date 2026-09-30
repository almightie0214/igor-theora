package flow

import (
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"testing"
)

func TestWorkflowSubunitsAndAcceptedNodeCompletion(t *testing.T) {
	r, q := settlementFixture(t)
	assertWorkflowRegisteredClaim(t, r, q)
	var previous string
	for i := 1; i <= 4; i++ {
		previous = completeWorkflowUnitFixture(t, r, q, i, previous)
	}
	var state string
	if err := r.store.db.QueryRow(`SELECT state FROM flow_work_progress WHERE project=? AND id=?`, q.Project, q.WorkUnit).Scan(&state); err != nil || state != "running" {
		t.Fatal("subunit counts advanced parent", state, err)
	}
	c := successResult(q)
	binding := reviewFixtureBinding()
	c.Completion = &CompletionEvidence{Session: "implementation-session", LedgerRevision: 5, Commit: binding.Commit, Tree: binding.Tree, Evidence: []string{"implementation-evidence"}}
	receipt, err := r.Settle(t.Context(), c)
	if err != nil || receipt.Completion == nil || receipt.Completion.PreviousCheckpoint != previous || receipt.Completion.WorkUnit != q.WorkUnit {
		t.Fatal(receipt, err)
	}
	workflow, err := r.QueryCurrentWorkflow(t.Context(), q.Project, q.Task)
	if err != nil || workflow.LastCheckpoint != receipt.Completion.ID {
		t.Fatal(workflow, err)
	}
	replay, err := r.Settle(t.Context(), c)
	if err != nil || !reflect.DeepEqual(receipt, replay) {
		t.Fatal("settlement duplicated completion", replay, err)
	}
	var count int
	if err = r.store.db.QueryRow(`SELECT count(*) FROM flow_completion_checkpoints WHERE workflow_id=?`, q.WorkflowRun).Scan(&count); err != nil || count != 5 {
		t.Fatal(count, err)
	}
}

func assertWorkflowRegisteredClaim(t *testing.T, r Root, q ExecutionRequest) {
	t.Helper()
	if q.WorkflowRun == "" || q.WorkUnit == "" {
		t.Fatal("claim did not register workflow work", q)
	}
	var registered WorkUnit
	if err := r.store.write(t.Context(), func(tx *sql.Tx) error {
		var err error
		registered, err = readWorkUnit(t.Context(), tx, q.Project, q.WorkflowRun, q.WorkUnit)
		return err
	}); err != nil || registered.ID != q.WorkUnit || registered.WorkflowRun != q.WorkflowRun || registered.ExecutorKey != q.ExecutorKey {
		t.Fatal("execution did not bind direct registered work", registered, err)
	}
}

func TestWorkflowRejectsUndeclaredAndForeignSubunit(t *testing.T) {
	r, q := settlementFixture(t)
	c := CompleteWorkUnitCommand{Project: q.Project, CommandID: "complete-missing", RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken, WorkUnit: "missing", Outcome: "done", CompletionEvidence: CompletionEvidence{Evidence: []string{"test"}}}
	if _, err := r.CompleteWorkUnit(t.Context(), c); !errors.Is(err, ErrWorkUnit) {
		t.Fatal("completion registered retrospectively", err)
	}
	c.WorkUnit = q.WorkUnit
	if _, err := r.CompleteWorkUnit(t.Context(), c); !errors.Is(err, ErrWorkUnit) {
		t.Fatal("subunit API accepted node", err)
	}
	register := RegisterWorkUnitCommand{Project: q.Project, CommandID: "bad-parent", RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken, Unit: WorkUnit{ID: "U1", Parent: "missing", WorkflowRun: q.WorkflowRun, Meaning: "subunit"}}
	if _, err := r.RegisterWorkUnit(t.Context(), register); !errors.Is(err, ErrWorkUnit) {
		t.Fatal("missing parent accepted", err)
	}
}

func TestWorkflowSessionPurposeFollowsWorkNotCheckpointProducer(t *testing.T) {
	g := WorkflowSpecification{Development: &DevelopmentWorkflowTemplate{Units: []DevelopmentWorkBinding{
		{ID: "implement", Stage: DevelopmentImplement}, {ID: "review-one", Stage: DevelopmentReview},
		{ID: "fix", Stage: DevelopmentFix}, {ID: "review-two", Stage: DevelopmentReview},
	}}}
	for _, binding := range g.Development.Units {
		g.Units = append(g.Units, WorkUnit{ID: binding.ID})
	}
	g = registeredSpecification(g, "workflow")
	implementation, first, fix, next := g.Units[0], g.Units[1], g.Units[2], g.Units[3]
	if fix.SessionPurpose != implementation.SessionPurpose {
		t.Fatal("fix abandoned implementation Session", fix)
	}
	if first.SessionPurpose == next.SessionPurpose || first.SessionPurpose == implementation.SessionPurpose {
		t.Fatal("independent reviews share a Session", first, next)
	}
}

func TestWorkflowReviewFixKeepsRunAndResolvesFindingsOnce(t *testing.T) {
	r, review := startDevelopmentSettlement(t, developmentSettlementBundle())
	before, err := r.QueryCurrentWorkflow(t.Context(), review.Project, "task-id")
	if err != nil {
		t.Fatal(err)
	}
	settleCorrectionAssignment(t, r, review)
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: review.Project, Goal: "goal-id", CommandID: "workflow-fix-claim"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	q := *claim.Request
	if q.WorkflowRun != before.ID {
		t.Fatal("fix created another workflow", q)
	}
	result := developmentStageResult(q, DevelopmentFix, DevelopmentSubmitted, "workflow-fixed")
	bindWorkflowFixEvidence(t, r, q, &result)
	receipt, err := r.SettleDevelopment(t.Context(), result, developmentApplication(t, r, result))
	if err != nil || receipt.Completion == nil || receipt.Completion.WorkflowRun != before.ID {
		t.Fatal(receipt, err)
	}
	assertResolvedWorkflowFindings(t, r, q, receipt)
}

func assertResolvedWorkflowFindings(t *testing.T, r Root, q ExecutionRequest, receipt SettleReceipt) {
	t.Helper()
	current, err := r.QueryCurrentWorkflow(t.Context(), q.Project, q.Task)
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := r.QueryCompletionCheckpoint(t.Context(), q.Project, current.LastCheckpoint)
	if err != nil || resolved.Outcome != "findings_resolved" || resolved.PreviousCheckpoint != receipt.Completion.ID {
		t.Fatal(resolved, err)
	}
	var count int
	if err = r.store.db.QueryRow(`SELECT count(*) FROM flow_completion_checkpoints WHERE workflow_id=? AND work_unit=?`, q.WorkflowRun, "findings:"+q.WorkUnit).Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
	var taskState string
	if err = r.store.db.QueryRow(`SELECT state FROM flow_tasks WHERE project=? AND id=?`, q.Project, q.Task).Scan(&taskState); err != nil || taskState == "succeeded" {
		t.Fatal("findings disposition promoted to Task success", taskState, err)
	}
}

func bindWorkflowFixEvidence(t *testing.T, r Root, q ExecutionRequest, result *SettleCommand) {
	t.Helper()
	material, err := r.ReadClaimMaterial(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	assignment, err := DecodeFixAssignment(material.Inputs["assignment"].Payload)
	if err != nil || assignment.Review == nil {
		t.Fatal(assignment, err)
	}
	binding := reviewFixtureBinding()
	result.Completion = &CompletionEvidence{Session: "implementation-session", LedgerRevision: 1, Commit: binding.Commit, Tree: binding.Tree, Evidence: []string{"verified-fix-evidence"}}
	result.FindingsResolved = &FindingsResolution{SourceReview: assignment.Lineage.SourceRun}
	for _, finding := range assignment.Review.Findings {
		result.FindingsResolved.Dispositions = append(result.FindingsResolved.Dispositions, FindingDisposition{Finding: finding.ID, Status: "applied", Evidence: "verified " + finding.ID})
	}
}

func completeWorkflowUnitFixture(t *testing.T, r Root, q ExecutionRequest, i int, previous string) string {
	t.Helper()
	binding := reviewFixtureBinding()
	id := fmt.Sprintf("implementation/U%d", i)
	command := RegisterWorkUnitCommand{Project: q.Project, CommandID: "register-" + id, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken,
		Unit: WorkUnit{ID: WorkID(id), WorkflowRun: q.WorkflowRun, Parent: q.WorkUnit, Meaning: id + " completed"}}
	unit, err := r.RegisterWorkUnit(t.Context(), command)
	if err != nil || unit.Parent != q.WorkUnit {
		t.Fatal(unit, err)
	}
	complete := CompleteWorkUnitCommand{Project: q.Project, CommandID: "complete-" + id, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken,
		WorkUnit: WorkID(id), Outcome: "completed", CompletionEvidence: CompletionEvidence{Session: "implementation-session", LedgerRevision: int64(i), Commit: binding.Commit, Tree: binding.Tree, Evidence: []string{"evidence:" + id}}}
	checkpoint, err := r.CompleteWorkUnit(t.Context(), complete)
	if err != nil || checkpoint.PreviousCheckpoint != previous || checkpoint.WorkflowRun != q.WorkflowRun {
		t.Fatal(checkpoint, err)
	}

	replay, err := r.CompleteWorkUnit(t.Context(), complete)
	if err != nil || !reflect.DeepEqual(replay, checkpoint) {
		t.Fatal("completion replay", replay, err)
	}
	complete.Outcome = "changed-outcome"
	if _, err = r.CompleteWorkUnit(t.Context(), complete); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatal("rebound completion accepted", err)
	}

	return checkpoint.ID
}

func TestCompleteWorkUnitAcceptsExactDispatchedResult(t *testing.T) {
	r, q := settlementFixture(t)
	result := successResult(q)
	command := CompleteWorkUnitCommand{Project: q.Project, CommandID: "complete-dispatched", RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken, WorkUnit: q.WorkUnit, Outcome: result.Outcome, Result: &result, CompletionEvidence: CompletionEvidence{Evidence: []string{"typed work completed"}}}
	assertDispatchedCompletionRejectsForeignWork(t, r, command)
	checkpoint, err := r.CompleteWorkUnit(t.Context(), command)
	if err != nil || checkpoint.WorkUnit != q.WorkUnit || checkpoint.SourceExecution != q.RunID || checkpoint.WorkflowRun != q.WorkflowRun || checkpoint.Outcome != result.Outcome {
		t.Fatal("typed dispatched completion lost immutable work identity", checkpoint, err)
	}
	current, err := r.QueryRuntime(t.Context(), q.Project, q.Goal)
	if err != nil || current.Snapshot.Units[q.WorkUnit].State != WorkSucceeded || len(current.Snapshot.Units[q.WorkUnit].Outputs) != len(result.Outputs) {
		t.Fatal("completion did not settle typed result and outputs", current, err)
	}
	r = reopenDevelopmentDatabase(t, r)
	before := developmentCounts(t, r)
	replay, err := r.CompleteWorkUnit(t.Context(), command)
	if err != nil || !reflect.DeepEqual(checkpoint, replay) || !reflect.DeepEqual(before, developmentCounts(t, r)) {
		t.Fatal("old lease replay changed completion", replay, err)
	}
}

func assertDispatchedCompletionRejectsForeignWork(t *testing.T, r Root, command CompleteWorkUnitCommand) {
	t.Helper()
	foreign := command
	foreign.CommandID, foreign.WorkUnit = "foreign-dispatched-completion", "n-b"
	before := developmentCounts(t, r)
	if _, err := r.CompleteWorkUnit(t.Context(), foreign); err == nil {
		t.Fatal("foreign dispatched work accepted")
	}
	if !reflect.DeepEqual(before, developmentCounts(t, r)) {
		t.Fatal("foreign work completed effects or released occupancy")
	}
	var checkpoints, observations int
	if err := r.store.db.QueryRow(`SELECT (SELECT count(*) FROM flow_completion_checkpoints),(SELECT count(*) FROM flow_execution_observations)`).Scan(&checkpoints, &observations); err != nil || checkpoints != 0 || observations != 0 {
		t.Fatal("foreign work persisted result evidence", checkpoints, observations, err)
	}
}
