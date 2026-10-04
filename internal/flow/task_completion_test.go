package flow

import (
	"database/sql"
	"reflect"
	"testing"
)

func TestTaskCompletionStartWorkflowsCoverSelectedMembership(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	p := mustStartPreview(t, r, caller, ExecutionTarget{Project: b.Project}, StartExact)
	receipt := startFromPreview(t, r, caller, p, "completion-project")
	if len(receipt.Workflows) != len(p.Members) || len(receipt.Paths) != 0 {
		t.Fatal("selected Tasks lost fresh registration", receipt)
	}
	for i, w := range receipt.Workflows {
		if w.Goal != p.Members[i].Goal || w.Task != p.Members[i].Task || w.WorkflowRun == "" {
			t.Fatal(w)
		}
		current, err := r.QueryCurrentWorkflow(t.Context(), b.Project, w.Task)
		if err != nil || current.ID != w.WorkflowRun {
			t.Fatal(current, err)
		}
	}
	if replay := startFromPreview(t, r, caller, p, "completion-project"); !reflect.DeepEqual(receipt, replay) {
		t.Fatal("replay changed workflows", replay)
	}
}

func TestTaskCompletionMissingSourceStartsFreshAndStopFencesClaim(t *testing.T) {
	r, b, q := providerRefusalFixture(t)
	command := providerStartCommand(t, r, q, "completion-recovery", false)
	receipt, err := r.StartExecution(t.Context(), ownerWakeCaller(q), command)
	if err != nil || len(receipt.Workflows) != 1 || receipt.Workflows[0].WorkflowRun == q.WorkflowRun || len(receipt.Sources) != 0 {
		t.Fatal(receipt, err)
	}
	if _, err = r.StopExecution(t.Context(), ownerWakeCaller(q), StopExecutionCommand{Target: command.Target, CommandID: "completion-stop", Reason: "stop"}); err != nil {
		t.Fatal(err)
	}
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "held-claim"})
	if err != nil || claim.Request != nil {
		t.Fatal("Stop did not fence new work", claim, err)
	}
	replay, err := r.StartExecution(t.Context(), ownerWakeCaller(q), command)
	if err != nil || !reflect.DeepEqual(receipt, replay) {
		t.Fatal("Stop changed original receipt", replay, err)
	}
	if mustExecutionScope(t, r, b.Project).Active {
		t.Fatal("receipt replay reactivated held execution")
	}
}

func TestTaskCompletionStartJournalFailureRollsBackScope(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	preview := mustStartPreview(t, r, caller, ExecutionTarget{Project: b.Project}, StartExact)
	if err := r.store.write(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.ExecContext(t.Context(), `CREATE TRIGGER fail_completion BEFORE INSERT ON flow_receipts WHEN NEW.command_id='completion-fault' BEGIN SELECT RAISE(ABORT,'completion fault'); END`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.StartExecution(t.Context(), caller, startCommand(preview, "completion-fault")); err == nil {
		t.Fatal("fault accepted")
	}
	if scope := mustExecutionScope(t, r, b.Project); scope.Revision != preview.ScopeRevision || len(scope.Members) != 0 {
		t.Fatal("membership escaped failed Start transaction", scope)
	}
	if paths, err := r.QueryTaskCompletionPaths(t.Context(), b.Project); err != nil || len(paths) != 0 {
		t.Fatal("recovery escaped failed Start transaction", paths, err)
	}
}

func TestTaskCompletionLineageKeepsEarlierWorkflowResults(t *testing.T) {
	b := prerequisiteBundle()
	b.Tasks[0].Workflow.Development.ConflictAnalysis.InvestigateStops = true
	r, stop := prerequisiteBlockedBundle(t, b)
	stop.Prerequisite, stop.Stop.MissingPrerequisite = nil, nil
	stop.Reason = "work_blocked"
	if _, err := r.Settle(t.Context(), stop); err != nil {
		t.Fatal(err)
	}
	before, err := r.QueryTaskCompletionLineage(t.Context(), b.Project, b.ID, b.Tasks[0].ID)
	if err != nil || len(before.Runs) == 0 {
		t.Fatal(before, err)
	}
	if _, err = r.RequestInvestigation(t.Context(), InvestigationRequest{Project: b.Project, Source: stop.RunID, CommandID: "completion-investigation"}); err != nil {
		t.Fatal(err)
	}
	after, err := r.QueryTaskCompletionLineage(t.Context(), b.Project, b.ID, b.Tasks[0].ID)
	if err != nil || after.WorkflowRun != before.WorkflowRun || after.IntentDigest != before.IntentDigest || !reflect.DeepEqual(after.Runs, before.Runs) {
		t.Fatal("prior workflow result disappeared or changed", before, after, err)
	}
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "completion-analysis"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	failed := successResult(*claim.Request)
	failed.CommandID, failed.ResultID = "completion-failed-analysis", "completion-failed-analysis"
	failed.Class, failed.Outcome, failed.Outputs = "fatal_failure", "", nil
	if _, err = r.Settle(t.Context(), failed); err != nil {
		t.Fatal(err)
	}
	caller := ownerWakeCaller(*claim.Request)
	preview := mustStartPreview(t, r, caller, ExecutionTarget{Project: b.Project, Goal: b.ID, Task: b.Tasks[0].ID}, StartExact)
	receipt := startFromPreview(t, r, caller, preview, "completion-after-investigation")
	assertRecoveryObligationSource(t, receipt, stop.RunID)
	assertRetainedTaskCompletionHistory(t, r, b, len(before.Runs)+1)

}

func assertRecoveryObligationSource(t *testing.T, receipt ExecutionStartReceipt, source string) {
	t.Helper()
	if len(receipt.Workflows) != 1 || len(receipt.Paths) != 0 || len(receipt.Sources) != 0 {
		t.Fatal("new Start inherited old source authority", source, receipt)
	}
}

func assertRetainedTaskCompletionHistory(t *testing.T, r Root, b GoalBundle, expected int) {
	t.Helper()
	retained, err := r.QueryTaskCompletionLineage(t.Context(), b.Project, b.ID, b.Tasks[0].ID)
	if err != nil || len(retained.Runs) != expected {
		t.Fatal("full immutable execution/analysis lineage was dropped", retained, err)
	}
}

func TestTaskCompletionNewStartReceiptSurvivesRestartWithoutAuthority(t *testing.T) {
	r, b, q := providerRefusalFixture(t)
	command := providerStartCommand(t, r, q, "completion-restart", false)
	receipt, err := r.StartExecution(t.Context(), ownerWakeCaller(q), command)
	if err != nil {
		t.Fatal(err)
	}
	reopened := reopenDevelopmentDatabase(t, r)
	if err = reopened.Initialize(t.Context(), RuntimePolicy{}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		replay, err := reopened.StartExecution(t.Context(), ownerWakeCaller(q), command)
		if err != nil || !reflect.DeepEqual(receipt, replay) {
			t.Fatal("restart lost exact receipt", replay, err)
		}
	}
	state, err := reopened.QueryExecutionStartReplayState(t.Context(), b.Project, command.CommandID)
	if err != nil || !state.Scope.Active || len(reopened.store.runtime.liveExecutions) != 0 {
		t.Fatal("receipt replay changed scope or dispatched an executor", state, err)
	}
	claim, err := reopened.Claim(t.Context(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "fresh-attempt-after-reopen"})
	if err != nil || claim.Request == nil || claim.Request.RunID == q.RunID {
		t.Fatal("new attempt missing or old execution reused", claim, err)
	}
	next := startFreshWorkflowRecovery(t, reopened, ExecutionRequest{Project: q.Project, Goal: q.Goal, Task: q.Task, RunID: "after-reopen"})
	if next.Workflows[0].WorkflowRun == receipt.Workflows[0].WorkflowRun {
		t.Fatal("new Start reused old workflow")
	}
}

func TestTaskCompletionActiveStartObservationDoesNotRegisterAnotherWorkflow(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	p := mustStartPreview(t, r, caller, ExecutionTarget{Project: b.Project}, StartExact)
	startFromPreview(t, r, caller, p, "completion-select")
	claim, err := r.ClaimProject(t.Context(), ProjectClaimCommand{Project: b.Project, CommandID: "completion-active"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	q := *claim.Request
	p = mustStartPreview(t, r, caller, ExecutionTarget{Project: b.Project, Goal: q.Goal, Task: q.Task}, StartExact)
	c := startCommand(p, "completion-observe-active")
	receipt, err := r.StartExecution(t.Context(), caller, c)
	if err != nil || receipt.Disposition != StartAlreadyRunning || len(receipt.Workflows) != 0 {
		t.Fatal(receipt, err)
	}
	settleProviderRefusal(t, r, q)
	replay, err := r.StartExecution(t.Context(), caller, c)
	if err != nil || !reflect.DeepEqual(receipt, replay) {
		t.Fatal("result changed receipt decision", replay, err)
	}
	current, err := r.QueryCurrentWorkflow(t.Context(), q.Project, q.Task)
	if err != nil || current.ID != q.WorkflowRun {
		t.Fatal("observation replaced current workflow", current, err)
	}
}
