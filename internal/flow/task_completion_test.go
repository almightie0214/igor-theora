package flow

import (
	"database/sql"
	"reflect"
	"testing"
	"time"
)

func TestTaskCompletionStartPathsCoverSelectedMembership(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	preview := mustStartPreview(t, r, caller, ExecutionTarget{Project: b.Project}, StartExact)
	receipt := startFromPreview(t, r, caller, preview, "completion-project")
	if len(receipt.Paths) != len(preview.Members) {
		t.Fatalf("selected Tasks lost their completion path: %+v", receipt)
	}
	for i, path := range receipt.Paths {
		if path.Ref != preview.Members[i] || path.Kind != CompletionWait || path.Reference == "" || path.IntentDigest == ([32]byte{}) || path.ScopeRevision != receipt.ScopeRevision {
			t.Fatalf("invalid completion path: %+v", path)
		}
	}
	if replay := startFromPreview(t, r, caller, preview, "completion-project"); !reflect.DeepEqual(receipt, replay) {
		t.Fatal("replay changed original paths", replay)
	}
}

func TestTaskCompletionMissingSourcePersistsRecoveryAndObservesHold(t *testing.T) {
	r, b, q := providerRefusalFixture(t)
	command := providerStartCommand(t, r, q, "completion-recovery", false)
	receipt, err := r.StartExecution(t.Context(), ownerWakeCaller(q), command)
	if err != nil || len(receipt.Paths) != 1 || receipt.Paths[0].Kind != CompletionRecovery || receipt.Paths[0].Owner != "flow" {
		t.Fatal("missing source has no recovery owner", receipt, err)
	}
	paths, err := r.QueryTaskCompletionPaths(t.Context(), b.Project)
	if err != nil || len(paths) != 1 || !reflect.DeepEqual(paths[0].Path, receipt.Paths[0]) || paths[0].Kind != CompletionRecovery {
		t.Fatal(paths, err)
	}
	if _, err = r.StopExecution(t.Context(), ownerWakeCaller(q), StopExecutionCommand{Target: command.Target, CommandID: "completion-stop", Reason: "stop"}); err != nil {
		t.Fatal(err)
	}
	paths, err = r.QueryTaskCompletionPaths(t.Context(), b.Project)
	if err != nil || len(paths) != 1 || paths[0].Kind != CompletionWait || paths[0].Reason != "execution_held" || !reflect.DeepEqual(paths[0].Path, receipt.Paths[0]) {
		t.Fatal("hold changed journal or failed to fence recovery", paths, err)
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
	if len(receipt.Paths) != 1 {
		t.Fatal("selected Task lost its completion obligation", receipt)
	}
	path := receipt.Paths[0]
	if path.Kind != CompletionRecovery || len(path.Sources) != 1 || path.Sources[0].Run != source {
		t.Fatal("exhausted investigation lost original source or recovery", path)
	}
}

func assertRetainedTaskCompletionHistory(t *testing.T, r Root, b GoalBundle, expected int) {
	t.Helper()
	retained, err := r.QueryTaskCompletionLineage(t.Context(), b.Project, b.ID, b.Tasks[0].ID)
	if err != nil || len(retained.Runs) != expected {
		t.Fatal("full immutable execution/analysis lineage was dropped", retained, err)
	}
}

func TestTaskCompletionRecoverySurvivesRestart(t *testing.T) {
	r, b, q := providerRefusalFixture(t)
	receipt, err := r.StartExecution(t.Context(), ownerWakeCaller(q), providerStartCommand(t, r, q, "completion-restart", false))
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(t.Context(), r.store.db)
	if err != nil {
		t.Fatal(err)
	}
	if err = reopened.Initialize(t.Context(), RuntimePolicy{LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		paths, err := reopened.QueryTaskCompletionPaths(t.Context(), b.Project)
		if err != nil || len(paths) != 1 || paths[0].Kind != CompletionWait || paths[0].Reason != "execution_scope_required" || !reflect.DeepEqual(paths[0].Path, receipt.Paths[0]) {
			t.Fatal("restart lost or duplicated obligation", paths, err)
		}
	}
	approveClaimFixture(t, reopened, b.Project)
	paths, err := reopened.QueryTaskCompletionPaths(t.Context(), b.Project)
	if err != nil || len(paths) != 1 || paths[0].Kind != CompletionRecovery || len(paths[0].Path.Sources) != 1 || paths[0].Path.Sources[0].Run != q.RunID {
		t.Fatal("explicit Start lost the retained recovery source", paths, err)
	}

}

func TestTaskCompletionActiveObservationChangesWithoutChangingReceipt(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	preview := mustStartPreview(t, r, caller, ExecutionTarget{Project: b.Project}, StartExact)
	startFromPreview(t, r, caller, preview, "completion-select")
	claim, err := r.ClaimProject(t.Context(), ProjectClaimCommand{Project: b.Project, CommandID: "completion-active"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	q := *claim.Request
	preview = mustStartPreview(t, r, caller, ExecutionTarget{Project: b.Project, Goal: q.Goal, Task: q.Task}, StartExact)
	receipt := startFromPreview(t, r, caller, preview, "completion-observe-active")
	if len(receipt.Paths) != 1 || receipt.Paths[0].Kind != CompletionActive {
		t.Fatal(receipt)
	}
	settleProviderRefusal(t, r, q)
	paths, err := r.QueryTaskCompletionPaths(t.Context(), b.Project)
	if err != nil {
		t.Fatal(err)
	}
	for _, observation := range paths {
		if observation.Path.Ref == receipt.Paths[0].Ref && (observation.Kind != CompletionRecovery || !reflect.DeepEqual(observation.Path, receipt.Paths[0])) {
			t.Fatal("old active receipt misrepresented current execution", observation)
		}
	}
}
