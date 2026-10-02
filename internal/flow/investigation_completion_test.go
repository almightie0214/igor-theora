package flow

import (
	"errors"
	"testing"
)

func exhaustedInvestigationFixture(t *testing.T) (Root, TaskCompletionRecoveryCommand, InvestigationQuery) {
	t.Helper()
	r, recovery, _ := taskCompletionRestartFixture(t, func(b *GoalBundle) { b.Tasks[0].Workflow.Development.ConflictAnalysis.MaxAnalyses = 1 })
	items, err := r.QueryInvestigations(t.Context(), recovery.Project)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		if item.Source.Run == recovery.SourceRun {
			if !item.AnalysisLimitReached || item.Proposal != nil || !item.Current {
				t.Fatal(item)
			}
			return r, recovery, item
		}
	}
	t.Fatal("source investigation absent")
	return Root{}, TaskCompletionRecoveryCommand{}, InvestigationQuery{}
}
func exhaustedCommand(item InvestigationQuery, id string) InvestigationCommand {
	return InvestigationCommand{Project: item.Source.Project, Source: item.Source.Run, CommandID: id, Disposition: InvestigationCompletionRecovery, ExpectedObservation: item.Observation, OwnerObservation: [32]byte{7}, ApplyObservation: [32]byte{8}}
}
func TestExhaustedInvestigationObserveReplayAndOwnerChange(t *testing.T) {
	r, _, item := exhaustedInvestigationFixture(t)
	c := exhaustedCommand(item, "owner-observe")
	first, err := r.RecordInvestigationRecovery(t.Context(), c, "observe", "owner=studio; condition=settled_effect_required", TaskCompletionRecoveryReceipt{})
	if err != nil {
		t.Fatal(err)
	}
	replay, err := r.RecordInvestigationRecovery(t.Context(), c, "observe", first.Reason, TaskCompletionRecoveryReceipt{})
	if err != nil || replay != first {
		t.Fatal(replay, err)
	}
	c.CommandID = "same-owner-new-command"
	if _, err = r.RecordInvestigationRecovery(t.Context(), c, "observe", first.Reason, TaskCompletionRecoveryReceipt{}); !errors.Is(err, ErrInvestigation) {
		t.Fatal(err)
	}
	c.CommandID = "changed-owner"
	c.OwnerObservation = [32]byte{9}
	if _, err = r.RecordInvestigationRecovery(t.Context(), c, "observe", "owner=crew; condition=current_authority_required", TaskCompletionRecoveryReceipt{}); err != nil {
		t.Fatal(err)
	}
}
func TestExhaustedInvestigationRecordsCommittedRecoveryAfterLostResponse(t *testing.T) {
	r, recovery, item := exhaustedInvestigationFixture(t)
	c := exhaustedCommand(item, "recovery-record")
	receipt, err := r.RecoverTaskCompletion(t.Context(), recovery)
	if err != nil {
		t.Fatal(err)
	}
	// The previous source is retired. Recording the exact committed receipt must
	// not attempt a second recovery or demand the pre-effect mutable observation.
	out, err := r.RecordInvestigationRecovery(t.Context(), c, "fresh_work", "owner validated fresh work", receipt)
	if err != nil {
		t.Fatal(err)
	}
	if out.Recovery != receipt.Reference || !out.CompletionRecovery {
		t.Fatal(out)
	}
	replay, err := r.RecordInvestigationRecovery(t.Context(), c, "fresh_work", "owner validated fresh work", receipt)
	if err != nil || replay != out {
		t.Fatal(replay, err)
	}
}
func TestExhaustedInvestigationStopBlocksRecoveryAndStalesObservation(t *testing.T) {
	r, recovery, item := exhaustedInvestigationFixture(t)
	caller := ExecutionControlCaller{Project: recovery.Project, Principal: "operator", Operator: true, AuthorityRevision: "test"}
	target := ExecutionTarget{Project: recovery.Project, Goal: recovery.Goal, Task: recovery.Task}
	mustStopExecution(t, r, caller, StopExecutionCommand{Target: target, CommandID: "stop-exhausted", ExpectedGeneration: recovery.HoldGeneration, Reason: "operator stop"})
	if _, err := r.RecoverTaskCompletion(t.Context(), recovery); err == nil {
		t.Fatal("Stop bypassed")
	}
	c := exhaustedCommand(item, "stale-observe")
	if _, err := r.RecordInvestigationRecovery(t.Context(), c, "observe", "owner=flow; condition=active_scope_required", TaskCompletionRecoveryReceipt{}); !errors.Is(err, ErrRevisionConflict) {
		t.Fatal(err)
	}
}

func TestExhaustedInvestigationStaleDeliveryReceiptDoesNotRewriteCurrentDecision(t *testing.T) {
	r, _, item := exhaustedInvestigationFixture(t)
	current := exhaustedCommand(item, "current-decision")
	decision, err := r.RecordInvestigationRecovery(t.Context(), current, "observe", "owner=studio; condition=settled_effect_required", TaskCompletionRecoveryReceipt{})
	if err != nil {
		t.Fatal(err)
	}
	stale := current
	stale.CommandID = "stale-delivery"
	stale.OwnerObservation = [32]byte{1}
	receipt, err := r.RejectExhaustedInvestigation(t.Context(), stale, "owner=bridge; condition=fresh_owner_observation_required")
	if err != nil {
		t.Fatal(err)
	}
	replay, found, err := r.InvestigationReceiptFor(t.Context(), stale)
	if err != nil || !found || replay != receipt {
		t.Fatal(replay, found, err)
	}
	items, err := r.QueryInvestigations(t.Context(), current.Project)
	if err != nil {
		t.Fatal(err)
	}
	for _, observed := range items {
		if observed.Source.Run == current.Source && *observed.Decision != decision {
			t.Fatal("stale command replaced current decision", observed.Decision)
		}
	}
}

func TestExhaustedInvestigationObservedOwnerCanLaterRecover(t *testing.T) {
	r, recovery, item := exhaustedInvestigationFixture(t)
	c := exhaustedCommand(item, "temporarily-blocked-owner")
	if _, err := r.RecordInvestigationRecovery(t.Context(), c, "observe", "owner=crew; condition=current_authority_required", TaskCompletionRecoveryReceipt{}); err != nil {
		t.Fatal(err)
	}
	// Recovery still requires the original current source, hold, and trusted
	// evidence; the observation itself grants no authority.
	receipt, err := r.RecoverTaskCompletion(t.Context(), recovery)
	if err != nil {
		t.Fatal(err)
	}
	c.CommandID = "owner-recovered"
	c.OwnerObservation = [32]byte{9}
	if _, err = r.RecordInvestigationRecovery(t.Context(), c, "fresh_work", "current owners validated", receipt); err != nil {
		t.Fatal(err)
	}
}
