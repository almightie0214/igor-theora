//go:build theora_fixture && windows

package bridge

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (f *sessionFixture) startOnly(t *testing.T) {
	f.bundle.Tasks = f.bundle.Tasks[:1]
	f.bundle.Edges = nil
	f.api(t, "/api/flow/publish", flow.PublishCommand{Project: "project", CommandID: "one-publish", Bundle: f.bundle}, nil)
	f.api(t, "/api/flow/policy", flow.UpdateExecutionPolicyCommand{Project: "project", CommandID: "one-policy", Limits: flow.ExecutionLimits{Concurrency: 2}, Reason: "fixture"}, nil)
	var p flow.ExecutionScopePreview
	f.api(t, "/api/flow/scope/preview", localScopePreview{Project: "project", Selection: flow.ExecutionScopeSelection{Mode: flow.ScopeProject}}, &p)
	f.api(t, "/api/flow/scope/approve", localScopeApproval{Project: "project", CommandID: "one-scope", Selection: p.Selection, ExpectedGraphs: p.Graphs, PreviewDigest: p.CandidateDigest}, nil)
}

func (f *sessionFixture) waitGate(t *testing.T) sessionGate {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		var gates []sessionGate
		f.api(t, "/api/development/gates", localQuery{Project: "project"}, &gates)
		if len(gates) > 0 {
			return gates[0]
		}
		var observation sessionObservation
		f.api(t, "/api/development/query", localQuery{Project: "project"}, &observation)
		if observation.LastError != "" {
			t.Fatal(observation)
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("Gate did not reach actual approval wait")
	return sessionGate{}
}

func (f *sessionFixture) reopen(t *testing.T) {
	t.Helper()
	var err error
	f.server, f.token, err = StartDevelopmentSession(context.Background(), f.config, f.session)
	if err != nil {
		t.Fatal(err)
	}
	model := httptest.NewServer(http.HandlerFunc(f.model))
	t.Cleanup(model.Close)
	wire := newProductionWireFixture(t)
	studio.UseCodexFixtureTransport(f.server.runtime.agents.store, &http.Client{Transport: developmentWire{wire, model.Client(), model.URL}})
	f.server.runtime.agents = newAgentRuntime(f.server.runtime.root)
}

func TestSessionGateShutdownFreshReentry(t *testing.T) {
	f := productPipelineFixture(t)
	registerGateRecoveryTask(t, f)
	started := waitProductGateBuild(t, f)
	// Obstruct only this attempt's output in private scratch. The actual build
	// and Studio validation must produce a non-cancellation failure receipt.
	if err := os.Mkdir(filepath.Join(started.Command.Scratch, "structural-gate", "structurecheck.exe"), 0700); err != nil {
		t.Fatal(err)
	}
	old := waitProductGateReceipt(t, f)
	if old.Observed.Cancelled || old.Observed.Receipt.Outcome != studio.StructuralGateOperationalFailure || !old.Observed.Receipt.Build.Activated || old.Observed.Receipt.Check.Activated || old.Source.RunState != "suspended" {
		t.Fatalf("actual Gate operational failure was not retained: state=%s operation=%s cancelled=%t outcome=%s build=%+v check=%+v", old.Source.RunState, old.Source.Operation.State, old.Observed.Cancelled, old.Observed.Receipt.Outcome, old.Observed.Receipt.Build, old.Observed.Receipt.Check)
	}
	finalizer := productStageRun(t, f, flow.DevelopmentFinalize)
	implementation := conflictTakeoverEvidenceSnapshot(t, f, finalizer)
	setProductRecoveryPause(t, f, true, "pause-failed-gate")
	if err := f.server.Close(); err != nil {
		t.Fatal(err)
	}
	reopenProductGateFixture(t, f)
	if _, err := f.server.runtime.root.flow.ResumeParked(t.Context(), flow.ResumeParkedCommand{Project: "project", CommandID: "deny-stale-gate", ExpectedRun: old.Source.Request.RunID}); err == nil {
		t.Fatal("generic Gate resume admitted")
	}
	setProductRecoveryPause(t, f, false, "continue-failed-gate")
	f.api(t, "/api/development/wake", sessionWakeCommand{Project: "project"}, nil)
	assertProductGateNeedsResume(t, f, old)
	resumeProductGateTask(t, f, old, "resume-failed-gate")
	waitProductCompletion(t, f, f.bundle, 2)
	assertProductGateFreshAttempt(t, f, old)
	assertConflictTakeoverEvidence(t, f, finalizer, implementation)
	t.Log("reopen and explicit task wake consumed the stopped Gate owner receipt; a fresh attempt completed with original round, budget and implementation evidence")
}

func TestSessionShutdownUnknownPreserved(t *testing.T) {
	f := newSessionFixture(t)
	f.start(t)
	select {
	case <-f.blocked:
	case <-time.After(30 * time.Second):
		t.Fatal("model never started")
	}
	f.api(t, "/api/flow/control", flow.SetExecutionPausedCommand{Project: "project", CommandID: "pause-unknown", ExpectedScopeRevision: 1, Paused: true, Reason: "cancel and preserve unknown"}, nil)
	if err := f.server.Close(); err != nil {
		t.Fatal(err)
	}
	f.once.Do(func() { close(f.release) })
	f.reopen(t)
	var state flow.RuntimeQuery
	f.api(t, "/api/flow/runtime/query", localQuery{Project: "project", Goal: "goal"}, &state)
	if state.Observation.QuarantinedSlots < 1 || state.Nodes["B-implement"].SlotState != "quarantined" {
		t.Fatal("unknown effects lost", state.Nodes)
	}
	run := state.Nodes["B-implement"].LatestRun
	if _, err := f.server.runtime.root.flow.ResumeParked(context.Background(), flow.ResumeParkedCommand{Project: "project", CommandID: "deny-unknown", ExpectedRun: run, BudgetReference: "not-authority"}); err == nil {
		t.Fatal("unknown automatically resumed")
	}
	if state.Snapshot.Nodes["E-input"].HasHistory {
		t.Fatal("excluded E started")
	}
	t.Log("shutdown drained owner results; reopen kept unknown reservation and excluded membership")
}
