//go:build theora_fixture && windows

package bridge

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestSessionApprovedGateCancelReentersAndCompletes(t *testing.T) {
	f := newSessionFixture(t)
	f.startOnly(t)
	old := f.waitGate(t)
	f.approve(t, old)
	// This file is created by the actual Go child, after process activation. Merely
	// observing intent/cache directory creation would not test cancellation in flight.
	marker := filepath.Join(old.Scope.Scratch, "structural-gate", "cache", "README")
	deadline := time.Now().Add(time.Minute)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatal("fresh Go build never activated", err)
	}
	f.api(t, "/api/flow/control", flow.SetExecutionPausedCommand{Project: "project", CommandID: "pause-inflight", ExpectedScopeRevision: 1, Paused: true, Reason: "cancel active gate"}, nil)
	if err := f.server.Close(); err != nil {
		t.Fatal(err)
	}
	ref, err := studio.ConfirmStructuralGateStopped(context.Background(), old.Scope.Scratch, old.Scope.Repository, old.Candidate)
	if err != nil {
		t.Fatal("owner could not confirm joined process", err)
	}
	evidence, err := studio.ReadStructuralGate(ref)
	if err != nil || !evidence.Build.Activated || evidence.Outcome != studio.StructuralGateOperationalFailure || evidence.Check.Activated {
		t.Fatal("did not cancel active build", evidence.Build, err)
	}
	f.reopen(t)
	var state flow.RuntimeQuery
	f.api(t, "/api/flow/runtime/query", localQuery{Project: "project", Goal: "goal"}, &state)
	if state.Observation.QuarantinedSlots != 0 || state.Nodes["A-structural_gate"].RunState != "suspended" {
		t.Fatal("joined cancellation remained unknown", state.Nodes)
	}
	implementation := state.Nodes["A-implement"].LatestRun
	next := reenterCancelledSessionGate(t, f, old, state)
	f.approve(t, next)
	awaitReenteredTaskCompletion(t, f, next, implementation)
}

func reenterCancelledSessionGate(t *testing.T, f *sessionFixture, old sessionGate, state flow.RuntimeQuery) sessionGate {
	t.Helper()
	var queue []flow.IntegrationEntry
	f.api(t, "/api/development/integration/query", sessionReconcileCommand{Project: "project", Goal: "goal", Task: "A"}, &queue)
	if len(queue) != 1 {
		t.Fatal(queue)
	}
	revision := state.Snapshot.Bundle.Tasks[0].Graph.Revision
	f.api(t, "/api/development/integration/settle", flow.SettleIntegrationReservationCommand{Project: "project", CommandID: "release-cancel", Reservation: queue[0].Identity, SourceRun: old.Run, ExpectedRevision: revision}, nil)
	f.api(t, "/api/development/integration/reenter", flow.ReenterIntegrationCommand{Project: "project", CommandID: "reenter-cancel", Reservation: queue[0].Identity, SourceRun: old.Run, ExpectedRevision: revision, BudgetReference: "authorized-cancel-recovery", MaxRounds: 3}, nil)
	f.api(t, "/api/flow/control", flow.SetExecutionPausedCommand{Project: "project", CommandID: "continue-cancel", ExpectedRevision: 1, ExpectedScopeRevision: 1, Reason: "recover joined gate"}, nil)
	next := f.waitGate(t)
	if next.Run == old.Run || next.ScopeDigest == old.ScopeDigest {
		t.Fatal("old execution reused")
	}
	return next
}

func awaitReenteredTaskCompletion(t *testing.T, f *sessionFixture, gate sessionGate, implementation string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		var state flow.RuntimeQuery
		f.api(t, "/api/flow/runtime/query", localQuery{Project: "project", Goal: "goal"}, &state)
		if state.Tasks["A"] == flow.TaskSucceeded {
			if state.Nodes["A-implement"].LatestRun != implementation {
				t.Fatal("successful implementation repeated")
			}
			head, err := studio.ObserveIntegrationHead(context.Background(), f.target)
			if err != nil || head != gate.Commit {
				t.Fatal("target ref differs from reviewed candidate", head, err)
			}
			t.Log("approved running build canceled and joined; fresh Prepare/Gate/Review/Publish completed; implementation retained; exact target ref confirmed")
			return
		}
		var observation sessionObservation
		f.api(t, "/api/development/query", localQuery{Project: "project"}, &observation)
		if observation.LastError != "" {
			t.Fatal(observation)
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("fresh pipeline did not complete")
}
