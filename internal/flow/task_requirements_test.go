package flow

import (
	"errors"
	"reflect"
	"testing"
)

func approveRequirements(t *testing.T, r Root, b GoalBundle, caller ExecutionControlCaller, id, text string) TaskRequirementsReceipt {
	t.Helper()
	p, err := r.PreviewTaskRequirements(t.Context(), caller, b.Project, b.ID, b.Tasks[0].ID, text)
	if err != nil {
		t.Fatal(err)
	}
	out, err := r.ApproveTaskRequirements(t.Context(), caller, TaskRequirementsCommand{CommandID: id, Preview: p})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
func commitRequirements(sources []WorkRecoveryBinding, commit func([]WorkRecoveryBinding) error) error {
	return commit(sources)
}

func TestTaskRequirementsApprovalAdoptionReplay(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	original, err := r.QueryTaskRequirements(t.Context(), b.Project, b.ID, b.Tasks[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	a := approveRequirements(t, r, b, caller, "amend-a", "new explicit requirements")
	if a.State != "approved_pending" {
		t.Fatal(a)
	}
	pending, err := r.QueryTaskRequirements(t.Context(), b.Project, b.ID, b.Tasks[0].ID)
	if err != nil || pending.Effective != original.Effective || len(pending.Amendments) != 1 {
		t.Fatal(pending, err)
	}
	adopted, err := r.ApplyTaskRequirements(t.Context(), caller, b.Project, a.CommandID, commitRequirements)
	if err != nil {
		t.Fatal(err)
	}
	if adopted.State != "adopted" || adopted.RequirementsRevision != original.RequirementsRevision+1 {
		t.Fatal(adopted)
	}
	replay, err := r.ApplyTaskRequirements(t.Context(), caller, b.Project, a.CommandID, func([]WorkRecoveryBinding, func([]WorkRecoveryBinding) error) error {
		t.Fatal("replayed adoption called guard")
		return nil
	})
	if err != nil || !reflect.DeepEqual(adopted, replay) {
		t.Fatal(replay, err)
	}
}

func TestTaskRequirementsOriginalBaselineRetained(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	original, err := r.QueryTaskRequirements(t.Context(), b.Project, b.ID, b.Tasks[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	a := approveRequirements(t, r, b, caller, "retain-baseline", "new full requirement")
	adopted, err := r.ApplyTaskRequirements(t.Context(), caller, b.Project, a.CommandID, commitRequirements)
	if err != nil {
		t.Fatal(err)
	}
	current, err := r.QueryTaskRequirements(t.Context(), b.Project, b.ID, b.Tasks[0].ID)
	if err != nil || current.Original != original.Original || current.WorkflowRun != original.WorkflowRun || current.RequirementsRevision != adopted.RequirementsRevision {
		t.Fatal(current, err)
	}
	if err = r.ValidateTaskRequirementsRevision(t.Context(), b.Project, b.ID, b.Tasks[0].ID, original.RequirementsRevision); err != nil {
		t.Fatal(err)
	}
}

func TestTaskRequirementsAuthPendingAndTransactionRollback(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	untrusted := caller
	untrusted.Operator = false
	if _, err := r.PreviewTaskRequirements(t.Context(), untrusted, b.Project, b.ID, b.Tasks[0].ID, "changed"); err == nil {
		t.Fatal("nonoperator preview")
	}
	a := approveRequirements(t, r, b, caller, "pending-change", "explicit new requirements")
	if _, err := r.ApplyTaskRequirements(t.Context(), untrusted, b.Project, a.CommandID, commitRequirements); err == nil {
		t.Fatal("nonoperator apply")
	}
	if _, err := r.ApplyTaskRequirements(t.Context(), caller, b.Project, a.CommandID, func([]WorkRecoveryBinding, func([]WorkRecoveryBinding) error) error { return ErrRequirementsPending }); !errors.Is(err, ErrRequirementsPending) {
		t.Fatal(err)
	}
	current, err := r.QueryTaskRequirements(t.Context(), b.Project, b.ID, b.Tasks[0].ID)
	if err != nil || current.RequirementsRevision != a.RequirementsRevision {
		t.Fatal(current, err)
	}
	if _, err = r.ApplyTaskRequirements(t.Context(), caller, b.Project, a.CommandID, commitRequirements); err != nil {
		t.Fatal(err)
	}
}

func TestTaskRequirementsRunningClaimCannotAdoptAndInputBoundary(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	approveClaimFixture(t, r, b.Project)
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "active"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	q := claim.Request
	p, err := r.PreviewTaskRequirements(t.Context(), caller, b.Project, b.ID, q.Task, "changed during call")
	if err != nil {
		t.Fatal(err)
	}
	a, err := r.ApproveTaskRequirements(t.Context(), caller, TaskRequirementsCommand{CommandID: "during-call", Preview: p})
	if err != nil {
		t.Fatal(err)
	}
	called := false
	err = r.WithTaskInputBoundary(t.Context(), ExecutionClaim{Project: q.Project, RunID: q.RunID}, func(boundary TaskInputBoundary) error {
		called = true
		if boundary.Task != q.Task || len(boundary.Candidates) != 1 || boundary.Candidates[0].RunID != q.RunID || boundary.RequirementsRevision != p.RequirementsRevision {
			t.Fatal(boundary)
		}
		return nil
	})
	if err != nil || !called {
		t.Fatal(err)
	}
	if _, err = r.ApplyTaskRequirements(t.Context(), caller, b.Project, a.CommandID, commitRequirements); !errors.Is(err, ErrRequirementsPending) {
		t.Fatal(err)
	}
}

const amendedTaskText = "Changed task goal\n\nNew approved constraints replace the original authority text."

func amendedParkedRequirementsFixture(t *testing.T) (Root, GoalBundle, ExecutionControlCaller, SettleCommand, RuntimeQuery) {
	t.Helper()
	b := prerequisiteBundle()
	r, stop := prerequisiteBlockedBundle(t, b)
	stop.Prerequisite = nil
	stop.Stop.MissingPrerequisite = nil
	stop.Reason = "work_blocked"
	if _, err := r.Settle(t.Context(), stop); err != nil {
		t.Fatal(err)
	}
	caller := ExecutionControlCaller{Project: b.Project, Principal: "operator", Operator: true, AuthorityRevision: "test"}
	before, err := r.QueryRuntime(t.Context(), b.Project, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	approved := approveRequirements(t, r, b, caller, "change-parked", amendedTaskText)
	if _, err = r.ApplyTaskRequirements(t.Context(), caller, b.Project, approved.CommandID, commitRequirements); err != nil {
		t.Fatal(err)
	}
	return r, b, caller, stop, before
}

func TestTaskRequirementsParkedDevelopmentPreservesHistory(t *testing.T) {
	r, b, _, stop, before := amendedParkedRequirementsFixture(t)
	after, err := r.QueryRuntime(t.Context(), b.Project, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	for id, unit := range before.Snapshot.Units {
		if unit.State == WorkSucceeded && !reflect.DeepEqual(unit, after.Snapshot.Units[id]) {
			t.Fatalf("accepted history changed %s", id)
		}
	}
	for _, binding := range lineageTask(after.Snapshot.Bundle, b.Tasks[0].ID).Workflow.Development.Units {
		if binding.ID == "B" && !binding.Retired {
			t.Fatal("prior work not retired")
		}
	}
	late := stop
	late.CommandID = "late-old-result"
	late.ResultID = "late-old-result"
	if _, err = r.Settle(t.Context(), late); err == nil {
		t.Fatal("late prior result accepted")
	}
}

func TestTaskRequirementsParkedDevelopmentUsesFreshMaterial(t *testing.T) {
	r, b, caller, _, _ := amendedParkedRequirementsFixture(t)
	current, err := r.QueryTaskRequirements(t.Context(), b.Project, b.ID, b.Tasks[0].ID)
	if err != nil || current.Effective != amendedTaskText {
		t.Fatal(current, err)
	}
	target := ExecutionTarget{Project: b.Project, Goal: b.ID, Task: b.Tasks[0].ID}
	startFromPreview(t, r, caller, mustStartPreview(t, r, caller, target, StartExact), "start-new-requirements")
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "new-requirements-claim"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	material, err := r.ReadClaimMaterial(t.Context(), *claim.Request)
	if err != nil || material.TaskObjective != amendedTaskText {
		t.Fatal(material, err)
	}
	if claim.Request.TaskGraph.Revision != current.RequirementsRevision || claim.Request.WorkUnit == "seed" || claim.Request.WorkflowRun != current.WorkflowRun {
		t.Fatal(claim.Request)
	}
	if claim.Request.FreshRecovery == nil {
		t.Fatal("prior accounting source omitted")
	}
}

func TestTaskRequirementsApprovalBasisRejectsStopAndAcceptedInputs(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	approveClaimFixture(t, r, b.Project)
	a := approveRequirements(t, r, b, caller, "before-stop", "new requirement")
	mustStopExecution(t, r, caller, StopExecutionCommand{Target: ExecutionTarget{Project: b.Project, Goal: b.ID, Task: b.Tasks[0].ID}, CommandID: "concurrent-stop", Reason: "operator stopped"})
	if _, err := r.ApplyTaskRequirements(t.Context(), caller, b.Project, a.CommandID, commitRequirements); !errors.Is(err, ErrRequirementsStale) {
		t.Fatal(err)
	}
}

func TestTaskRequirementsAdoptionRollbackLeavesNoPartialRevision(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	a := approveRequirements(t, r, b, caller, "atomic-change", "changed atomic requirement")
	before := queryCounts(t, r)
	_, err := r.store.db.Exec(`CREATE TRIGGER fail_requirements_adoption BEFORE INSERT ON flow_events WHEN json_extract(NEW.evidence,'$.Kind')='task_requirements_adopted' BEGIN SELECT RAISE(ABORT,'test commit interruption'); END`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.ApplyTaskRequirements(t.Context(), caller, b.Project, a.CommandID, commitRequirements); err == nil {
		t.Fatal("expected interrupted transaction")
	}
	if after := queryCounts(t, r); after != before {
		t.Fatalf("partial transaction: before=%v after=%v", before, after)
	}
	current, err := r.QueryTaskRequirements(t.Context(), b.Project, b.ID, b.Tasks[0].ID)
	if err != nil || current.RequirementsRevision != a.RequirementsRevision {
		t.Fatal(current, err)
	}
	if _, err = r.store.db.Exec(`DROP TRIGGER fail_requirements_adoption`); err != nil {
		t.Fatal(err)
	}
	adopted, err := r.ApplyTaskRequirements(t.Context(), caller, b.Project, a.CommandID, commitRequirements)
	if err != nil || adopted.State != "adopted" {
		t.Fatal(adopted, err)
	}
}

func activeRequirementsFixture(t *testing.T) (Root, GoalBundle, ExecutionControlCaller, ExecutionRequest) {
	t.Helper()
	r, b, caller := scopedControlFixture(t)
	approveClaimFixture(t, r, b.Project)
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "complete-original"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	return r, b, caller, *claim.Request
}

func TestTaskRequirementsAcceptedInputInvalidatesApproval(t *testing.T) {
	r, b, caller, claim := activeRequirementsFixture(t)
	p, err := r.PreviewTaskRequirements(t.Context(), caller, b.Project, b.ID, claim.Task, "new completed requirements")
	if err != nil {
		t.Fatal(err)
	}
	a, err := r.ApproveTaskRequirements(t.Context(), caller, TaskRequirementsCommand{CommandID: "pre-completion-approval", Preview: p})
	if err != nil {
		t.Fatal(err)
	}
	settleScopeTask(t, r, claim)
	if _, err = r.ApplyTaskRequirements(t.Context(), caller, b.Project, a.CommandID, commitRequirements); !errors.Is(err, ErrRequirementsStale) {
		t.Fatal(err)
	}
}

func TestTaskRequirementsCompletedTaskCanAmend(t *testing.T) {
	r, b, caller, claim := activeRequirementsFixture(t)
	settleScopeTask(t, r, claim)
	fresh, err := r.PreviewTaskRequirements(t.Context(), caller, b.Project, b.ID, claim.Task, "new completed requirements")
	if err != nil {
		t.Fatal(err)
	}
	a, err := r.ApproveTaskRequirements(t.Context(), caller, TaskRequirementsCommand{CommandID: "post-completion-approval", Preview: fresh})
	if err != nil {
		t.Fatal(err)
	}
	adopted, err := r.ApplyTaskRequirements(t.Context(), caller, b.Project, a.CommandID, commitRequirements)
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := r.QueryRuntime(t.Context(), b.Project, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if unit := runtime.Snapshot.Units[claim.WorkUnit]; unit.State != WorkSucceeded || unit.AcceptedRun != claim.RunID {
		t.Fatal(unit)
	}
	if runtime.Tasks[claim.Task] == TaskSucceeded {
		t.Fatal("old completion satisfied amended task")
	}
	replay, err := r.ApproveTaskRequirements(t.Context(), caller, TaskRequirementsCommand{CommandID: a.CommandID, Preview: fresh})
	if err != nil || replay.State != "approved_pending" {
		t.Fatal(replay, err)
	}
	again, err := r.ApplyTaskRequirements(t.Context(), caller, b.Project, a.CommandID, commitRequirements)
	if err != nil || !reflect.DeepEqual(adopted, again) {
		t.Fatal(again, err)
	}
}

func TestTaskRequirementsConcurrentApprovalsRequireNewDifference(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	a := approveRequirements(t, r, b, caller, "amend-a", "first requirement")
	second := approveRequirements(t, r, b, caller, "amend-b", "independent requirement")
	pending, err := r.QueryTaskRequirements(t.Context(), b.Project, b.ID, b.Tasks[0].ID)
	if err != nil || len(pending.Amendments) != 2 {
		t.Fatal(pending, err)
	}
	if _, err = r.ApplyTaskRequirements(t.Context(), caller, b.Project, a.CommandID, commitRequirements); err != nil {
		t.Fatal(err)
	}
	if _, err = r.ApplyTaskRequirements(t.Context(), caller, b.Project, second.CommandID, commitRequirements); !errors.Is(err, ErrRequirementsStale) {
		t.Fatal(err)
	}
	current, err := r.QueryTaskRequirements(t.Context(), b.Project, b.ID, b.Tasks[0].ID)
	if err != nil || current.Amendments[1].State != "confirmation_required" {
		t.Fatal(current, err)
	}
}

func TestTaskRequirementsPriorFailureCannotFailNewRequirements(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	approveClaimFixture(t, r, b.Project)
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "fail-original"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	result := successResult(*claim.Request)
	result.Class = "fatal_failure"
	result.Outcome = ""
	result.Outputs = nil
	joinExecutionFixture(t, r, result.Project, result.RunID)
	if _, err = r.Settle(t.Context(), result); err != nil {
		t.Fatal(err)
	}
	p, err := r.PreviewTaskRequirements(t.Context(), caller, b.Project, b.ID, claim.Request.Task, "new requirement after failure")
	if err != nil {
		t.Fatal(err)
	}
	a, err := r.ApproveTaskRequirements(t.Context(), caller, TaskRequirementsCommand{CommandID: "after-failure", Preview: p})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.ApplyTaskRequirements(t.Context(), caller, b.Project, a.CommandID, commitRequirements); err != nil {
		t.Fatal(err)
	}
	target := ExecutionTarget{Project: b.Project, Goal: b.ID, Task: claim.Request.Task}
	startFromPreview(t, r, caller, mustStartPreview(t, r, caller, target, StartExact), "start-after-failure")
	fresh, err := r.Claim(t.Context(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "fresh-after-failure"})
	if err != nil || fresh.Request == nil {
		t.Fatal(fresh, err)
	}
	settleScopeTask(t, r, *fresh.Request)
	runtime, err := r.QueryRuntime(t.Context(), b.Project, b.ID)
	if err != nil || runtime.Tasks[claim.Request.Task] != TaskSucceeded {
		t.Fatal(runtime.Tasks, err)
	}
	var preserved int
	if err = r.store.db.QueryRow(`SELECT count(*) FROM flow_work_results WHERE project=? AND execution_id=? AND decision_reason='fatal_failure'`, b.Project, claim.Request.RunID).Scan(&preserved); err != nil || preserved != 1 {
		t.Fatal(preserved, err)
	}
}

func TestTaskRequirementsAdoptionDoesNotInheritActiveSiblingScope(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	approveClaimFixture(t, r, b.Project)
	first, err := r.Claim(t.Context(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "first-task"})
	if err != nil || first.Request == nil {
		t.Fatal(first, err)
	}
	settleScopeTask(t, r, *first.Request)
	sibling, err := r.Claim(t.Context(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "active-sibling"})
	if err != nil || sibling.Request == nil {
		t.Fatal(sibling, err)
	}
	a := approveRequirements(t, r, b, caller, "amend-with-sibling", "amended task needs Start")
	if _, err = r.ApplyTaskRequirements(t.Context(), caller, b.Project, a.CommandID, commitRequirements); err != nil {
		t.Fatal(err)
	}
	next, err := r.Claim(t.Context(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "before-explicit-start"})
	if err != nil {
		t.Fatal(err)
	}
	if next.Request != nil && next.Request.Task == first.Request.Task {
		t.Fatal("amendment inherited prior scope", next)
	}
	target := ExecutionTarget{Project: b.Project, Goal: b.ID, Task: first.Request.Task}
	startFromPreview(t, r, caller, mustStartPreview(t, r, caller, target, StartExact), "explicit-amended-start")
	started, err := r.Claim(t.Context(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "after-explicit-start"})
	if err != nil || started.Request == nil {
		t.Fatal(started, err)
	}
	if started.Request.Task != first.Request.Task {
		t.Fatal(started)
	}
}
