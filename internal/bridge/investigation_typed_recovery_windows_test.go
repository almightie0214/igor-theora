//go:build theora_fixture && windows

package bridge

import (
	"context"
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
	before, err := f.server.runtime.root.flow.QueryExecutionScope(t.Context(), "project")
	if err != nil || !before.Active {
		t.Fatalf("settled Review lost original Start before scheduler shutdown: scope=%+v error=%v", before, err)
	}
	session := f.server.development
	// Drain only this fixture scheduler between owner operations. This is not a
	// user Stop, scope mutation or authority grant; no worker is active now.
	session.cancel()
	<-session.done
	drained, err := f.server.runtime.root.flow.QueryExecutionScope(t.Context(), "project")
	if err != nil || !drained.Active || drained.CommandID != before.CommandID || drained.Revision != before.Revision {
		t.Fatalf("scheduler shutdown changed original Start: before=%+v after=%+v error=%v", before, drained, err)
	}
	requirements, err := f.server.runtime.root.flow.QueryTaskRequirements(t.Context(), "project", bundle.ID, bundle.Tasks[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	reconcileTypedExhaustion(t, f, bundle)
	// Resume the ordinary production scheduler within the original Start. Its
	// real Crew, Studio, workspace and invocation owners admit the next Review.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	runner, err := flow.StartExecutionRunner(ctx, f.server.runtime.root.flow, "project", session.executionRunnerPorts())
	if err != nil {
		t.Fatal(err)
	}
	defer runner.Close()
	second := waitClarificationReviewStop(t, f, bundle.ID, bundle.Tasks[0].ID, string(first.ID))
	assertTypedRecoveryContinuity(t, f, before, requirements, first, second)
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
	after, err := f.server.runtime.root.flow.QueryExecutionScope(t.Context(), "project")
	if err != nil || after.CommandID != before.CommandID || after.Revision != before.Revision {
		t.Fatal("exhaustion recovery required an unrequested Start", before, after, err)
	}
	if second.Admission.Review.Candidate != first.Admission.Review.Candidate || second.Admission.Review.Gate != first.Admission.Review.Gate || second.Admission.Budget.PreviousRun != first.ID {
		t.Fatal("typed recovery changed exact candidate or reset accounting", second)
	}
	old, err := f.server.runtime.agents.store.Manifest(t.Context(), first.Admission.Lane, first.ID)
	if err != nil || !reflect.DeepEqual(old, first) {
		t.Fatal("typed recovery mutated source packet", err)
	}
	current, err := f.server.runtime.root.flow.QueryTaskRequirements(t.Context(), requirements.Project, requirements.Goal, requirements.Task)
	if err != nil || current.Effective != requirements.Effective || len(current.Amendments) != 0 {
		t.Fatal("typed recovery amended original intent", current, err)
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
	peer.loseResponse = true
	if err = maestro.Incidents.ReconcileInvestigations(t.Context(), peer, "project"); err == nil {
		t.Fatal("lost committed completion response was hidden")
	}
	command := peer.last
	if err = maestro.Incidents.ReconcileInvestigations(t.Context(), peer, "project"); err != nil {
		t.Fatal(err)
	}
	decision, err := f.server.applyInvestigation(t.Context(), command)
	if err != nil || decision.Recovery == "" || !decision.CompletionRecovery || (decision.Action != "fresh_work" && decision.Action != "continue_work") {
		t.Fatal("typed owner recovery was not committed", decision, err)
	}
}
