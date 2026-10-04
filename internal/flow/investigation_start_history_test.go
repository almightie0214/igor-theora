package flow

import (
	"reflect"
	"slices"
	"testing"
)

func TestInvestigationHistoryDoesNotBlockNotificationsAfterNewStart(t *testing.T) {
	r, _, source := acceptedInvestigationFixture(t, nil)
	before, err := r.QueryInvestigations(t.Context(), source.Project)
	if err != nil || len(before) != 1 {
		t.Fatal(before, err)
	}
	caller := ownerWakeCaller(ExecutionRequest{Project: source.Project})
	target := ExecutionTarget{Project: source.Project, Goal: source.Goal, Task: source.Task}
	preview := mustStartPreview(t, r, caller, target, StartExact)
	started := startFromPreview(t, r, caller, preview, "fresh-after-analysis")
	if len(started.Workflows) != 1 || started.Workflows[0].WorkflowRun == before[0].Analysis.WorkflowRun {
		t.Fatal("no fresh workflow", started)
	}
	assertRetiredInvestigationHistory(t, r, before[0])
	seed := claimOperation(t, r, ClaimCommand{Project: source.Project, Goal: source.Goal, CommandID: "new-seed"})
	settleRecoveredSeed(t, r, prerequisiteBundle(), seed)
	current := claimOperation(t, r, ClaimCommand{Project: source.Project, Goal: source.Goal, CommandID: "new-source"})
	stopped := successResult(current)
	stopped.CommandID, stopped.ResultID = "new-runtime-failure", "new-runtime-failure"
	stopped.Class, stopped.Reason, stopped.Outcome, stopped.Outputs = "parked", "execution_investigation_required", "", nil
	if _, err = r.Settle(t.Context(), stopped); err != nil {
		t.Fatal(err)
	}
	notifications, err := r.QueryInvestigationNotifications(t.Context(), source.Project)
	if err != nil || len(notifications) != 2 {
		t.Fatalf("new incident hidden by history: %v %v", notifications, err)
	}
	index := slices.IndexFunc(notifications, func(item InvestigationQuery) bool { return item.Source.Run == current.RunID })
	if index < 0 || !notifications[index].Current || notifications[index].Analysis != nil {
		t.Fatal("current incident not deliverable", notifications)
	}
	analysis, err := r.RequestInvestigation(t.Context(), InvestigationRequest{Project: source.Project, Source: current.RunID, CommandID: "investigate-current"})
	if err != nil || analysis.WorkflowRun != current.WorkflowRun {
		t.Fatal("same Start investigation rejected", analysis, err)
	}
	claimed := claimOperation(t, r, ClaimCommand{Project: source.Project, Goal: source.Goal, CommandID: "claim-current-analysis"})
	if claimed.WorkUnit != analysis.WorkUnit || claimed.WorkflowRun != current.WorkflowRun {
		t.Fatal("analysis escaped accepted Start", claimed)
	}
}

func assertRetiredInvestigationHistory(t *testing.T, r Root, before InvestigationQuery) {
	t.Helper()
	history, err := r.QueryInvestigations(t.Context(), before.Source.Project)
	if err != nil || len(history) != 1 {
		t.Fatalf("retired analysis must remain readable: %v %v", history, err)
	}
	if history[0].Current || !reflect.DeepEqual(history[0].Analysis, before.Analysis) || history[0].Run != before.Run || !reflect.DeepEqual(history[0].Proposal, before.Proposal) {
		t.Fatal("retired analysis identity/result changed", history[0])
	}
	notifications, err := r.QueryInvestigationNotifications(t.Context(), before.Source.Project)
	if err != nil || len(notifications) != 1 || notifications[0].Current {
		t.Fatalf("retired analysis poisoned notification query: %v %v", notifications, err)
	}
}
