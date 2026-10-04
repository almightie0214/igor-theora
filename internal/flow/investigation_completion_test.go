package flow

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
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
			return r, completionCommandForInvestigation(t, r, item.Source), item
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
	forged := receipt
	forged.WorkUnit += "/forged"
	if _, err := r.RecordInvestigationRecovery(t.Context(), c, "fresh_work", "forged owner receipt", forged); !errors.Is(err, ErrInvestigation) {
		t.Fatal("uncommitted recovery receipt accepted", err)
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

func TestInvestigationSealedCommandAndReceiptRetainExactIdentity(t *testing.T) {
	r, _, item := exhaustedInvestigationFixture(t)
	// This is persisted input, not an executable recovery request.
	original := struct {
		CompletionObservationOnly                             bool `json:",omitempty"`
		Project                                               ProjectKey
		CommandID, Source, AnalysisRun, Artifact, Disposition string
		Digest, OwnerObservation, ApplyObservation            [32]byte
		ExpectedObservation                                   [32]byte
		Conflict                                              *InvestigationConflictOwnerProof `json:"-"`
	}{CompletionObservationOnly: true, Project: item.Source.Project, CommandID: "sealed-command", Source: item.Source.Run, Disposition: "completion_recovery", OwnerObservation: [32]byte{7}, ApplyObservation: [32]byte{8}, ExpectedObservation: item.Observation}
	raw := canonicalJSON(original)
	var command InvestigationCommand
	if err := json.Unmarshal(raw, &command); err != nil {
		t.Fatal(err)
	}
	digest := commandDigest("investigation_apply", original)
	if !bytes.Equal(raw, canonicalJSON(command)) || digest != commandDigest("investigation_apply", command) {
		t.Fatal("sealed command identity changed")
	}
	originalReceipt := struct {
		CompletionRecovery            bool `json:",omitempty"`
		Observation, OwnerObservation [32]byte
		Action, Reason, Artifact      string
		Recovery                      string `json:",omitempty"`
		Resumed                       bool
	}{CompletionRecovery: true, Observation: item.Observation, OwnerObservation: command.OwnerObservation, Action: "fresh_work", Reason: "previously recorded result", Recovery: "sealed-recovery"}
	if err := r.store.write(t.Context(), func(tx *sql.Tx) error {
		return persistCommand(t.Context(), tx, command.Project, command.CommandID, command.Source, command.Source, digest, originalReceipt)
	}); err != nil {
		t.Fatal(err)
	}
	before := developmentCounts(t, r)
	got, found, err := r.InvestigationReceiptFor(t.Context(), command)
	if err != nil || !found || !bytes.Equal(canonicalJSON(originalReceipt), canonicalJSON(got)) {
		t.Fatal("sealed receipt changed", got, found, err)
	}
	var stored []byte
	if err = r.store.db.QueryRow(`SELECT result_identity FROM flow_receipts WHERE project=? AND command_id=?`, command.Project, command.CommandID).Scan(&stored); err != nil || !bytes.Equal(stored, canonicalJSON(originalReceipt)) {
		t.Fatal("stored receipt rewritten", err)
	}
	if !reflect.DeepEqual(before, developmentCounts(t, r)) {
		t.Fatal("receipt lookup changed history")
	}
}
