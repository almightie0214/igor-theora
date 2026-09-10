//go:build theora_fixture && windows

package bridge

import (
	"context"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestSessionGateViolationParksWithRealEvidence(t *testing.T) {
	f := newSessionFixture(t)
	f.hardViolation.Store(true)
	f.startOnly(t, nil)
	gate := f.waitGate(t)
	f.approve(t, gate)
	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		var state flow.RuntimeQuery
		f.api(t, "/api/flow/runtime/query", localQuery{Project: "project", Goal: "goal"}, &state)
		if state.Nodes["A-structural_gate"].RunState == "suspended" {
			assertGateViolationParked(t, f, state, gate)
			return
		}
		var observation sessionObservation
		f.api(t, "/api/development/query", localQuery{Project: "project"}, &observation)
		if observation.LastError != "" {
			t.Fatal(observation)
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("hard violation left active Gate")
}

func assertGateViolationParked(t *testing.T, f *sessionFixture, state flow.RuntimeQuery, gate sessionGate) {
	t.Helper()
	if state.Observation.ActiveSlots != 0 || state.Observation.QuarantinedSlots != 0 || state.Snapshot.Nodes["A-review"].HasHistory || state.Snapshot.Nodes["A-publish_integration"].HasHistory {
		t.Fatal("Gate policy failure orphaned claim or admitted successors")
	}
	var detail flow.RunDetail
	f.api(t, "/api/run/query", localRunQuery{Project: "project", Goal: "goal", Run: gate.Run}, &detail)
	if detail.Class != "parked" || detail.EffectState != "settled" || detail.RemainingWork != flow.GateRepairRequired || detail.GateReport == nil {
		t.Fatal("missing exact repair evidence", detail)
	}
	report, err := studio.ReadStructuralGate(studio.StructuralGateReference(detail.GateReport.Binding.Gate))
	if err != nil || report.Outcome != studio.StructuralGateViolation || report.Candidate != gate.Candidate {
		t.Fatal(report, err)
	}
	reopenGateViolation(t, f)
}

func reopenGateViolation(t *testing.T, f *sessionFixture) {
	t.Helper()
	f.api(t, "/api/flow/control", flow.SetExecutionPausedCommand{Project: "project", CommandID: "pause-failed-gate", ExpectedScopeRevision: 1, Paused: true, Reason: "operator repair required"}, nil)
	if err := f.server.Close(); err != nil {
		t.Fatal(err)
	}
	f.reopen(t)
	after, err := f.server.runtime.root.flow.QueryRuntime(context.Background(), "project", "goal")
	if err != nil || after.Observation.QuarantinedSlots != 0 || after.Nodes["A-structural_gate"].RunState != "suspended" {
		t.Fatal("reopen changed drained policy failure", err)
	}
	t.Log("real fresh checker hard violation retained exact Gate report; parked/settled; no Review/Publish or orphan/quarantine before/after reopen")
}
