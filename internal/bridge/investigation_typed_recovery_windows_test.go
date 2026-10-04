//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/maestro/incident"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// Real product owner setup creates the workspace, implementation, candidate,
// Gate and independent Review. No receipt or OwnerEvidence is manufactured.
func TestTypedReviewExhaustionRecoversThroughMaestroAndBridge(t *testing.T) {
	f := productPipelineFixture(t)
	defer logReviewFixtureFailure(t, f)
	installClarificationReviewModel(t, f)
	bundle := registerTypedExhaustionTask(t, f)
	first := waitClarificationReviewStop(t, f, bundle.ID, bundle.Tasks[0].ID, "")
	before := drainTypedReviewScheduler(t, f)
	source := captureTypedRecoverySource(t, f, bundle, first)
	reconcileTypedExhaustion(t, f, bundle)
	second, state := completeTypedRecovery(t, f, bundle, before)
	assertTypedRecoveryAccounting(t, f, source, second, state)
	assertTypedRecoveryContinuity(t, f, before, source.Requirements, first, second)
	assertTypedRecoverySourceUnchanged(t, f, source)
}

// Draining the fixture scheduler does not Stop or replace its active approval.
func drainTypedReviewScheduler(t *testing.T, f *sessionFixture) flow.ExecutionScopeReceipt {
	t.Helper()
	before, err := f.server.runtime.root.flow.QueryExecutionScope(t.Context(), "project")
	if err != nil || !before.Active {
		t.Fatalf("settled Review lost original Start before scheduler shutdown: scope=%+v error=%v", before, err)
	}
	session := f.server.development
	session.cancel()
	<-session.done
	drained, err := f.server.runtime.root.flow.QueryExecutionScope(t.Context(), "project")
	if err != nil || !drained.Active || drained.CommandID != before.CommandID || drained.Revision != before.Revision {
		t.Fatalf("scheduler shutdown changed original Start: before=%+v after=%+v error=%v", before, drained, err)
	}
	return before
}

type typedRecoverySource struct {
	Manifest     studio.RunManifest
	Admission    []byte
	Budget       studio.BudgetSummary
	Requirements flow.TaskRequirementsQuery
	RetryCount   int
}

// Review has no mutable implementation workspace continuation. Capture the
// authentic source account independently from the fresh recovery admission.
func captureTypedRecoverySource(t *testing.T, f *sessionFixture, bundle flow.GoalBundle, first studio.RunManifest) typedRecoverySource {
	t.Helper()
	out := typedRecoverySource{Manifest: first, Budget: projectRunBudget(t, f, first)}
	var err error
	out.Requirements, err = f.server.runtime.root.flow.QueryTaskRequirements(t.Context(), "project", bundle.ID, bundle.Tasks[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.server.runtime.database.QueryRow(`SELECT admission FROM studio_runs WHERE run_id=?`, first.ID).Scan(&out.Admission); err != nil {
		t.Fatal(err)
	}
	state, err := f.server.runtime.root.flow.QueryRuntime(t.Context(), "project", bundle.ID)
	if err != nil {
		t.Fatal(err)
	}
	out.RetryCount = state.Units[flow.WorkID(first.Admission.Origin.WorkExecution.WorkUnit)].RetryCount
	return out
}

func completeTypedRecovery(t *testing.T, f *sessionFixture, bundle flow.GoalBundle, before flow.ExecutionScopeReceipt) (studio.RunManifest, flow.RuntimeQuery) {
	t.Helper()
	recoveredScope, err := f.server.runtime.root.flow.QueryExecutionScope(t.Context(), "project")
	if err != nil || recoveredScope.CommandID != before.CommandID || recoveredScope.Revision != before.Revision || recoveredScope.Epoch != before.Epoch || !recoveredScope.Active {
		t.Fatal("automatic replacement changed Start authority", recoveredScope, err)
	}
	// The first provider returned a real work stop. The ordinary fixture model
	// now passes Review and must reach confirmed publication in the same Start.
	model := httptest.NewServer(projectBudgetModel(t, f.model, nil))
	defer model.Close()
	wire := newProductionWireFixture(t)
	studio.UseCodexFixtureTransport(f.server.runtime.agents.store, &http.Client{Transport: developmentWire{wire, model.Client(), model.URL}})
	f.server.runtime.agents = newAgentRuntime(f.server.runtime.root)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	runner, err := flow.StartExecutionRunner(ctx, f.server.runtime.root.flow, "project", f.server.development.executionRunnerPorts())
	if err != nil {
		t.Fatal(err)
	}
	defer runner.Close()
	waitProductCompletion(t, f, bundle)
	f.bundle = bundle
	second, err := f.server.runtime.agents.store.WorkExecutionManifest(t.Context(), "project", productStageRun(t, f, flow.DevelopmentReview))
	if err != nil {
		t.Fatal(err)
	}
	state, err := f.server.runtime.root.flow.QueryRuntime(t.Context(), "project", bundle.ID)
	if err != nil {
		t.Fatal(err)
	}
	if state.Goal != flow.GoalSucceeded || state.Tasks[bundle.Tasks[0].ID] != flow.TaskSucceeded {
		t.Fatal("recovered workflow did not complete", state.Tasks)
	}
	return second, state
}

func assertTypedRecoveryAccounting(t *testing.T, f *sessionFixture, source typedRecoverySource, second studio.RunManifest, state flow.RuntimeQuery) {
	t.Helper()
	if state.Units[flow.WorkID(second.Admission.Origin.WorkExecution.WorkUnit)].RetryCount != source.RetryCount {
		t.Fatal("recovery reset retry state")
	}
	oldBudget, newBudget := projectRunBudget(t, f, source.Manifest), projectRunBudget(t, f, second)
	if oldBudget.Identity != newBudget.Identity || newBudget.InputTokens < oldBudget.InputTokens || newBudget.OutputTokens < oldBudget.OutputTokens || newBudget.CostNanoUSD < oldBudget.CostNanoUSD || !reflect.DeepEqual(oldBudget.ModelRetryCharges, newBudget.ModelRetryCharges) {
		t.Fatal("recovery reset cumulative budget/retry charges", oldBudget, newBudget)
	}
}

func assertTypedRecoverySourceUnchanged(t *testing.T, f *sessionFixture, source typedRecoverySource) {
	t.Helper()
	var admission []byte
	if err := f.server.runtime.database.QueryRow(`SELECT admission FROM studio_runs WHERE run_id=?`, source.Manifest.ID).Scan(&admission); err != nil || !bytes.Equal(admission, source.Admission) {
		t.Fatal("source manifest bytes changed", err)
	}
	old, err := f.server.runtime.agents.store.Manifest(t.Context(), source.Manifest.Admission.Lane, source.Manifest.ID)
	if err != nil || !reflect.DeepEqual(old, source.Manifest) {
		t.Fatal("typed recovery mutated source packet", err)
	}
	if got := projectRunBudget(t, f, source.Manifest); !reflect.DeepEqual(got, source.Budget) {
		t.Fatal("source terminal accounting changed")
	}
}

func registerTypedExhaustionTask(t *testing.T, f *sessionFixture) flow.GoalBundle {
	t.Helper()
	draft := GoalDraft{Project: "project", RegistrationKey: strings.Repeat("ce", 32), Title: "Typed bounded investigation recovery", Template: "development", Tasks: []GoalDraftTask{{Title: "A", Content: "write a unique source record and review its existing acceptance evidence"}}}
	command, problems := authorGoal(draft, f.target.RepositoryRefKey, f.server.handler.config.AuthorityRevision)
	if len(problems) != 0 {
		t.Fatal(problems)
	}
	command.Bundle.Tasks[0].Workflow.Development.ConflictAnalysis.MaxAnalyses = 1
	f.api(t, "/api/flow/publish", command, nil)
	startSessionExecution(t, f.server, sessionStartCommand(t, f.server, flow.ExecutionTarget{Project: "project"}, "typed-original-start"))
	return command.Bundle
}

func exhaustTypedAnalysisBeforeDispatch(t *testing.T, f *sessionFixture, bundle flow.GoalBundle) {
	t.Helper()
	// The analysis executor fails before Studio admission/provider dispatch. This
	// records a real unsuccessful Flow attempt, not model or effect success.
	claim, err := f.server.runtime.root.flow.Claim(t.Context(), flow.ClaimCommand{Project: "project", Goal: bundle.ID, CommandID: "typed-analysis-unavailable", ReplayClass: flow.ReplaySideEffectFree})
	if err != nil || claim.Request == nil || !strings.Contains(string(claim.Request.WorkUnit), "/investigation/") {
		t.Fatal("Maestro did not register the bounded analysis", claim, err)
	}
	failure := agentResultCommand(*claim.Request)
	failure.CommandID, failure.ResultID = "typed-analysis-failed", "typed-analysis-failed"
	failure.Class, failure.Reason, failure.EffectState = "fatal_failure", "fixture_analysis_executor_unavailable_before_dispatch", "settled"
	if _, err = f.server.runtime.root.flow.Settle(t.Context(), failure); err != nil {
		t.Fatal(err)
	}
}

func assertTypedRecoveryContinuity(t *testing.T, f *sessionFixture, before flow.ExecutionScopeReceipt, requirements flow.TaskRequirementsQuery, first, second studio.RunManifest) {
	t.Helper()
	assertTypedCompletionScope(t, f, before)
	if second.ID == first.ID || second.Admission.Origin.WorkExecution.WorkUnit == first.Admission.Origin.WorkExecution.WorkUnit || second.Admission.Recovery == nil || second.Admission.Origin.WorkExecution.WorkflowRun != first.Admission.Origin.WorkExecution.WorkflowRun || second.Admission.Review.Candidate != first.Admission.Review.Candidate || second.Admission.Review.Gate != first.Admission.Review.Gate || second.Admission.Budget.PreviousRun != first.ID {
		t.Fatal("typed recovery changed exact candidate or reset accounting", second)
	}
	current, err := f.server.runtime.root.flow.QueryTaskRequirements(t.Context(), requirements.Project, requirements.Goal, requirements.Task)
	if err != nil || current.Effective != requirements.Effective || len(current.Amendments) != 0 {
		t.Fatal("typed recovery amended original intent", current, err)
	}
}

func assertTypedCompletionScope(t *testing.T, f *sessionFixture, before flow.ExecutionScopeReceipt) {
	t.Helper()
	after, err := f.server.runtime.root.flow.QueryExecutionScope(t.Context(), "project")
	if err != nil || after.CommandID != before.CommandID || after.Epoch != before.Epoch || after.Revision != before.Revision+1 || after.Active || after.EndReason != "quiescent" {
		t.Fatal("completion did not quiesce the original Start", before, after, err)
	}
}

func reconcileTypedExhaustion(t *testing.T, f *sessionFixture, bundle flow.GoalBundle) {
	t.Helper()
	maestro, err := incident.OpenProcessStore(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer maestro.Close()
	peer := &completionBridgePeer{server: f.server}
	if err = maestro.Incidents.ReconcileInvestigations(t.Context(), peer, "project"); err != nil {
		t.Fatal(err)
	}
	exhaustTypedAnalysisBeforeDispatch(t, f, bundle)
	plan, err := f.server.runtime.root.flow.PlanTaskCompletionRecovery(t.Context(), "project", bundle.ID, bundle.Tasks[0].ID)
	if err != nil {
		t.Fatal("automatic recovery planning failed", err)
	}
	peer.loseResponse = true
	if err = maestro.Incidents.ReconcileInvestigations(t.Context(), peer, "project"); err == nil {
		t.Fatal("lost committed completion response was hidden")
	}
	command := peer.last
	if err = maestro.Incidents.ReconcileInvestigations(t.Context(), peer, "project"); err != nil {
		t.Fatal(err)
	}
	decision, err := f.server.applyInvestigation(t.Context(), command)
	if err != nil || decision.Recovery == "" || !decision.CompletionRecovery || decision.Action != "fresh_work" {
		t.Fatal("typed owner recovery was not committed", decision, err)
	}
	receipt, found, err := f.server.runtime.root.flow.LookupTaskCompletionRecovery(t.Context(), plan)
	if err != nil || !found || receipt.Continued || receipt.WorkUnit == plan.SourceWork {
		t.Fatal("unfinished Review was not replaced", receipt, found, err)
	}

}
