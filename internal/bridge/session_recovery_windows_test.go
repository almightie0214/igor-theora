//go:build theora_fixture && windows

package bridge

import (
	"context"
	"encoding/json"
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
	t.Fatal("Gate did not reach actual approval wait", f.server.development.observe())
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
	var original flow.RuntimeQuery
	f.api(t, "/api/flow/runtime/query", localQuery{Project: "project", Goal: "goal"}, &original)
	run := original.Nodes["B-implement"].LatestRun
	if run == "" {
		t.Fatal("blocked model has no original Run")
	}
	f.api(t, "/api/flow/control", flow.SetExecutionPausedCommand{Project: "project", CommandID: "pause-unknown", ExpectedScopeRevision: 1, Paused: true, Reason: "cancel and preserve unknown"}, nil)
	if err := f.server.Close(); err != nil {
		t.Fatal(err)
	}
	f.once.Do(func() { close(f.release) })
	f.reopen(t)
	var state flow.RuntimeQuery
	f.api(t, "/api/flow/runtime/query", localQuery{Project: "project", Goal: "goal"}, &state)
	if state.Nodes["B-implement"].LatestRun != run || state.Nodes["B-implement"].RunState == "succeeded" || state.Observation.ActiveSlots != 0 {
		t.Fatal("old Run or its execution fence changed on reopen", state.Nodes["B-implement"], state.Observation)
	}
	var control flow.ExecutionControlQuery
	f.api(t, "/api/flow/control/query", localQuery{Project: "project"}, &control)
	if !control.Control.Paused {
		t.Fatal("pause was lost on reopen", control)
	}
	assertShutdownModelEvidence(t, f, run)
	if _, err := f.server.runtime.root.flow.ResumeParked(context.Background(), flow.ResumeParkedCommand{Project: "project", CommandID: "deny-unknown", ExpectedRun: run, BudgetReference: "not-authority"}); err == nil {
		t.Fatal("unknown automatically resumed")
	}
	assertPausedSessionWake(t, f)
	if state.Snapshot.Nodes["E-input"].HasHistory {
		t.Fatal("excluded E started")
	}
	t.Log("reopen kept the original Run, unknown usage and local retry evidence; paused wake made no new request")
}

func assertShutdownModelEvidence(t *testing.T, f *sessionFixture, run string) {
	t.Helper()
	manifest, err := f.server.runtime.agents.store.NodeRunManifest(t.Context(), "project", run)
	if err != nil {
		t.Fatal(err)
	}
	var dispatch string
	if err := f.server.runtime.database.QueryRow(`SELECT dispatch FROM studio_http_intents WHERE run_id=? LIMIT 1`, manifest.ID).Scan(&dispatch); err != nil {
		t.Fatal(err)
	}
	evidence, err := f.server.runtime.agents.store.DispatchEvidence(t.Context(), manifest.Admission.Lane, manifest.ID, dispatch)
	if err != nil {
		t.Fatal(err)
	}
	var budgetRaw []byte
	if err := f.server.runtime.database.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, manifest.ID).Scan(&budgetRaw); err != nil {
		t.Fatal(err)
	}
	var budget studio.BudgetSummary
	if err := json.Unmarshal(budgetRaw, &budget); err != nil {
		t.Fatal(err)
	}
	var localAbandon int
	if err := f.server.runtime.database.QueryRow(`SELECT count(*) FROM studio_http_responses WHERE dispatch=? AND kind='retry_disposition'`, dispatch).Scan(&localAbandon); err != nil {
		t.Fatal(err)
	}
	if evidence.OAuth == nil || evidence.OAuth.NoDispatch || evidence.OAuth.Result.Terminal.Effect == "ended" ||
		localAbandon != 1 || len(budget.ModelRetryCharges) != 1 || budget.InvocationMeterTotal("input").Value != nil {
		t.Fatal("local model abandonment erased original dispatch or unknown usage", evidence, budget)
	}
}

func assertPausedSessionWake(t *testing.T, f *sessionFixture) {
	t.Helper()
	session := f.server.development
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		observation := session.observe()
		if observation.Reason == "execution_paused" && observation.Active == 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if observation := session.observe(); observation.Reason != "execution_paused" || observation.Active != 0 {
		t.Fatal("development loop did not reach a paused wait", observation)
	}
	// The public wake returns this pre-wake observation. The live loop replaces
	// it only after completing its next ordinary dispatch cycle.
	const marker = "awaiting-test-wake"
	session.record(marker, nil, nil, 0)
	var intentsBefore, intentsAfter int
	if err := f.server.runtime.database.QueryRow(`SELECT count(*) FROM studio_http_intents`).Scan(&intentsBefore); err != nil {
		t.Fatal(err)
	}
	var signaled sessionObservation
	f.api(t, "/api/development/wake", sessionWakeCommand{Project: "project"}, &signaled)
	if signaled.Reason != marker {
		t.Fatal("wake did not start from the observed paused wait", signaled)
	}
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		observation := session.observe()
		if observation.Reason == "execution_paused" && observation.Active == 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if observation := session.observe(); observation.Reason != "execution_paused" || observation.Active != 0 {
		t.Fatal("live development loop did not finish the wake cycle", observation)
	}
	if err := f.server.runtime.database.QueryRow(`SELECT count(*) FROM studio_http_intents`).Scan(&intentsAfter); err != nil || intentsAfter != intentsBefore {
		t.Fatal("paused wake dispatched another model call", intentsBefore, intentsAfter, err)
	}
}
