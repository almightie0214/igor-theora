//go:build theora_fixture && windows

package bridge

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (f *sessionFixture) startOnly(t *testing.T, steps *uint64) {
	f.bundle.Tasks = f.bundle.Tasks[:1]
	f.bundle.Edges = nil
	f.api(t, "/api/flow/publish", flow.PublishCommand{Project: "project", CommandID: "one-publish", Bundle: f.bundle}, nil)
	f.api(t, "/api/flow/policy", flow.UpdateExecutionPolicyCommand{Project: "project", CommandID: "one-policy", Limits: flow.ExecutionLimits{Concurrency: 2, Budget: flow.ExecutionBudget{MaxSteps: steps}}, Reason: "fixture"}, nil)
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
	f.server.runtime.agents = newAgentRuntime(f.server.runtime.root, f.server.runtime.agents.store)
}

func TestSessionGateShutdownFreshReentry(t *testing.T) {
	f := newSessionFixture(t)
	f.startOnly(t, nil)
	old := f.waitGate(t)
	if os.Getenv("THEORA_SESSION_BROWSER") == "1" {
		f.browser(t, "gate-proposal", map[string]any{"run": old.Run})
		f.browser(t, "pause", map[string]any{})
	} else {
		f.api(t, "/api/flow/control", flow.SetExecutionPausedCommand{Project: "project", CommandID: "pause", ExpectedScopeRevision: 1, Paused: true, Reason: "shutdown waiting approval"}, nil)
	}
	if err := f.server.Close(); err != nil {
		t.Fatal(err)
	}
	f.reopen(t)
	if os.Getenv("THEORA_SESSION_BROWSER") == "1" {
		f.browser(t, "reconnect", map[string]any{})
	}
	var state flow.RuntimeQuery
	f.api(t, "/api/flow/runtime/query", localQuery{Project: "project", Goal: "goal"}, &state)
	if state.Nodes["A-structural_gate"].RunState != "suspended" || state.Observation.QuarantinedSlots != 0 {
		t.Fatal("known no-effect wait was not drained", state.Nodes)
	}
	if _, err := f.server.runtime.root.flow.ResumeParked(context.Background(), flow.ResumeParkedCommand{Project: "project", CommandID: "deny-stale-gate", ExpectedRun: old.Run}); err == nil {
		t.Fatal("generic Gate resume admitted")
	}
	var queue []flow.IntegrationEntry
	f.api(t, "/api/development/integration/query", sessionReconcileCommand{Project: "project", Goal: "goal", Task: "A"}, &queue)
	if len(queue) != 1 {
		t.Fatal(queue)
	}
	revision := state.Snapshot.Bundle.Tasks[0].Graph.Revision
	f.api(t, "/api/development/integration/settle", flow.SettleIntegrationReservationCommand{Project: "project", CommandID: "release", Reservation: queue[0].Identity, SourceRun: old.Run, ExpectedRevision: revision}, nil)
	f.api(t, "/api/development/integration/reenter", flow.ReenterIntegrationCommand{Project: "project", CommandID: "fresh-round", Reservation: queue[0].Identity, SourceRun: old.Run, ExpectedRevision: revision, BudgetReference: "operator-fresh-round", MaxRounds: 3}, nil)
	f.api(t, "/api/flow/control", flow.SetExecutionPausedCommand{Project: "project", CommandID: "unpause", ExpectedRevision: 1, ExpectedScopeRevision: 1, Reason: "fresh round configured"}, nil)
	next := f.waitGate(t)
	if next.Run == old.Run || next.ScopeDigest == old.ScopeDigest || next.ApprovalID != "" {
		t.Fatal("old capability restored")
	}
	p := next.Profile
	_, err := f.server.development.approveGate(context.Background(), sessionApprovalCommand{Project: "project", Run: next.Run, Approval: studio.ApprovalCommand{Project: "project", Command: "wrong-scope", Approver: "operator", PolicyRevision: "session", Profile: p.ID, Platform: p.Platform, ProfileRevision: p.Revision, ScopeDigest: old.ScopeDigest, RiskRevision: p.RiskRevision, RiskDigest: p.RiskDigest, ApprovedAt: time.Now(), ExpiresAt: time.Now().Add(time.Minute)}})
	if err == nil {
		t.Fatal("old candidate approval accepted")
	}
	t.Log("Gate wait drained; pause persisted; old Gate resume denied; fresh owner reentry generated new approval scope")
}

func TestSessionImplementationBudgetContinuation(t *testing.T) {
	f := newSessionFixture(t)
	limit := uint64(1)
	f.startOnly(t, &limit)
	deadline := time.Now().Add(30 * time.Second)
	var first string
	for time.Now().Before(deadline) {
		var q flow.RuntimeQuery
		f.api(t, "/api/flow/runtime/query", localQuery{Project: "project", Goal: "goal"}, &q)
		n := q.Nodes["A-implement"]
		if n.RunState == "suspended" {
			first = n.LatestRun
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if first == "" {
		t.Fatal("budget park absent")
	}
	prior := developmentManifest(t, f.server.runtime, first)
	limit = 4
	f.api(t, "/api/flow/policy", flow.UpdateExecutionPolicyCommand{Project: "project", CommandID: "more-budget", ExpectedRevision: 1, Limits: flow.ExecutionLimits{Concurrency: 2, Budget: flow.ExecutionBudget{MaxSteps: &limit}}, Reason: "explicit remaining work"}, nil)
	f.api(t, "/api/development/resume", flow.ResumeParkedCommand{Project: "project", CommandID: "continue", ExpectedRun: first, BudgetReference: "remaining-work-budget"}, nil)
	gate := f.waitGate(t)
	if gate.Run == "" {
		t.Fatal("continued implementation did not prepare")
	}
	q, err := f.server.runtime.root.flow.QueryRuntime(context.Background(), "project", "goal")
	if err != nil {
		t.Fatal(err)
	}
	next := developmentManifest(t, f.server.runtime, q.Nodes["A-implement"].LatestRun)
	if next.ID == prior.ID || next.Admission.Lane != prior.Admission.Lane || next.Admission.Execution.Workspace != prior.Admission.Execution.Workspace || next.Admission.CrewDigest != prior.Admission.CrewDigest || next.Admission.Budget.PreviousRun != prior.ID {
		t.Fatal("continuation replaced exact ownership")
	}
	if prior.Admission.Budget.MaxSteps.Value != 1 || next.Admission.Budget.MaxSteps.Value != 4 {
		t.Fatal("budget snapshot mutation")
	}
	t.Log("settled ReplayUnknown checkpoint explicitly resumed with exact workspace/Lane/Crew and cumulative budget predecessor")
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
