package bridge

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/maestro/incident"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// This adapter invokes the production Bridge handlers, retaining their owner
// observations and apply checks. It neither invents decisions nor owner evidence.
type completionBridgePeer struct {
	server       *LocalAPIServer
	last         flow.InvestigationCommand
	deliveries   int
	loseResponse bool
}

func (p *completionBridgePeer) QueryInvestigations(ctx context.Context, project flow.ProjectKey) ([]flow.InvestigationQuery, error) {
	return p.server.queryInvestigationNotifications(ctx, project)
}
func (p *completionBridgePeer) RequestInvestigation(ctx context.Context, c flow.InvestigationRequest) (flow.InvestigationReceipt, error) {
	return p.server.runtime.root.flow.RequestInvestigation(ctx, c)
}
func (p *completionBridgePeer) ReplanInvestigation(ctx context.Context, c flow.ReplanInvestigationCommand) (flow.InvestigationReceipt, error) {
	return p.server.replanInvestigation(ctx, c)
}
func (p *completionBridgePeer) ApplyInvestigation(ctx context.Context, c flow.InvestigationCommand) (flow.InvestigationDecision, error) {
	p.last = c
	p.deliveries++
	decision, err := p.server.applyInvestigation(ctx, c)
	if err == nil && p.loseResponse {
		p.loseResponse = false
		return flow.InvestigationDecision{}, errors.New("fixture loses committed response")
	}
	return decision, err
}

func exhaustedBridgeFixture(t *testing.T) (*LocalAPI, *bridgeRuntime, *completionBridgePeer, flow.ExecutionRequest, studio.RunManifest) {
	t.Helper()
	api, _, rt := localAPIFixture(t)
	bundle := conflictResultBundle()
	if _, err := rt.root.flow.Publish(t.Context(), flow.PublishCommand{Project: bundle.Project, CommandID: "exhaustion-publish", Bundle: bundle}); err != nil {
		t.Fatal(err)
	}
	approveFlowFixture(t, rt.root.flow, "project")
	source := harnessClaim(t, rt.root.flow, "exhaustion-source")
	manifest := admitDetailFixture(t, rt, source)
	settleBriefingStop(t, rt, source)
	analysis, err := rt.root.flow.RequestInvestigation(t.Context(), flow.InvestigationRequest{Project: "project", Source: source.RunID, CommandID: "single-investigation"})
	if err != nil {
		t.Fatal(err)
	}
	q := harnessClaim(t, rt.root.flow, "failed-analysis")
	if q.WorkUnit != analysis.WorkUnit {
		t.Fatal("wrong investigation claim", q)
	}
	failure := agentResultCommand(q)
	failure.CommandID, failure.ResultID = "failed-analysis-result", "failed-analysis-result"
	failure.Class, failure.Reason, failure.EffectState = "fatal_failure", "fixture_analysis_unavailable", "settled"
	if _, err = rt.root.flow.Settle(t.Context(), failure); err != nil {
		t.Fatal(err)
	}
	session := &developmentSession{rt: rt, config: DevelopmentSessionConfig{API: api.config, Tasks: []DevelopmentTaskConfig{{Goal: "goal", Task: "A", Units: map[flow.WorkID]AgentBinding{"produce": {ExecutorKey: "test-script"}}}}}}
	server := &LocalAPIServer{runtime: rt, development: session}
	rt.api = server
	t.Cleanup(func() { rt.api = nil })
	return api, rt, &completionBridgePeer{server: server}, source, manifest
}

func TestMaestroExhaustedInvestigationUnsupportedBoundaryObserved(t *testing.T) {
	_, rt, peer, source, old := exhaustedBridgeFixture(t)
	before, err := rt.root.flow.QueryExecutionScope(t.Context(), "project")
	if err != nil {
		t.Fatal(err)
	}
	requirements, err := rt.root.flow.QueryTaskRequirements(t.Context(), "project", "goal", "A")
	if err != nil {
		t.Fatal(err)
	}
	assertOriginalStartRecoveryNeed(t, rt, source.RunID)
	maestro, err := incident.OpenProcessStore(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer maestro.Close()
	for range 2 {
		if err = maestro.Incidents.ReconcileInvestigations(t.Context(), peer, "project"); err != nil {
			t.Fatal(err)
		}
	}
	assertExhaustedFlowObserveReplay(t, peer)
	if q, err := rt.root.flow.Claim(t.Context(), flow.ClaimCommand{Project: "project", Goal: "goal", CommandID: "unsupported-no-fresh"}); err != nil || q.Request != nil {
		t.Fatal("unsupported boundary created work", q, err)
	}
	assertMaestroRecoveryPreservedOwners(t, rt, before, requirements, old)
}

func TestMaestroExhaustedInvestigationBlockedOwnerRemainsObserved(t *testing.T) {
	_, rt, peer, _, _ := exhaustedBridgeFixture(t)
	// Removing configured successor authority changes an actual Bridge boundary;
	// it does not forge accounting or claim an unresolved effect was settled.
	peer.server.development.config.Tasks = nil
	maestro, err := incident.OpenProcessStore(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer maestro.Close()
	for range 2 {
		if err = maestro.Incidents.ReconcileInvestigations(t.Context(), peer, "project"); err != nil {
			t.Fatal(err)
		}
	}
	decision, err := peer.server.applyInvestigation(t.Context(), peer.last)
	if err != nil || decision.Action != "observe" || !strings.Contains(decision.Reason, "owner=bridge") || decision.Recovery != "" {
		t.Fatal("blocked owner was silently recovered", decision, err)
	}
	if peer.deliveries != 1 {
		t.Fatal("unchanged blocked owner retried", peer.deliveries)
	}
	if q, err := rt.root.flow.Claim(t.Context(), flow.ClaimCommand{Project: "project", Goal: "goal", CommandID: "blocked-no-fresh"}); err != nil || q.Request != nil {
		t.Fatal("blocked owner created work", q, err)
	}
}

func assertMaestroRecoveryPreservedOwners(t *testing.T, rt *bridgeRuntime, before flow.ExecutionScopeReceipt, requirements flow.TaskRequirementsQuery, old studio.RunManifest) {
	t.Helper()
	after, err := rt.root.flow.QueryExecutionScope(t.Context(), "project")
	if err != nil || after.CommandID != before.CommandID || after.Revision != before.Revision {
		t.Fatal("Maestro issued implicit Start", before, after, err)
	}
	current, err := rt.root.flow.QueryTaskRequirements(t.Context(), "project", "goal", "A")
	if err != nil || current.Effective != requirements.Effective || len(current.Amendments) != 0 {
		t.Fatal("recovery amended requirements", current, err)
	}
	original, err := rt.agents.store.Manifest(t.Context(), old.Admission.Lane, old.ID)
	if err != nil || !reflect.DeepEqual(original, old) {
		t.Fatal("recovery mutated original admission", err)
	}
}

func TestMaestroExhaustedInvestigationReplaysLostObservedResponse(t *testing.T) {
	_, rt, peer, _, _ := exhaustedBridgeFixture(t)
	maestro, err := incident.OpenProcessStore(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer maestro.Close()
	peer.loseResponse = true
	if err = maestro.Incidents.ReconcileInvestigations(t.Context(), peer, "project"); err == nil {
		t.Fatal("lost response was hidden")
	}
	command := peer.last
	if err = maestro.Incidents.ReconcileInvestigations(t.Context(), peer, "project"); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(command, peer.last) {
		t.Fatal("uncertain command identity changed")
	}
	result, err := peer.server.applyInvestigation(t.Context(), command)
	if err != nil || result.Action != "observe" || result.Recovery != "" || !strings.Contains(result.Reason, "supported_completion_stage_and_dependency_identity_required") {
		t.Fatal("lost response lost concrete owner observation", result, err)
	}
	if q, err := rt.root.flow.Claim(t.Context(), flow.ClaimCommand{Project: "project", Goal: "goal", CommandID: "after-lost-observe"}); err != nil || q.Request != nil {
		t.Fatal("replayed observation created work", q, err)
	}
}

func assertOriginalStartRecoveryNeed(t *testing.T, rt *bridgeRuntime, source string) {
	t.Helper()
	paths, err := rt.root.flow.QueryTaskCompletionPaths(t.Context(), "project")
	if err != nil || len(paths) != 1 || paths[0].Path.Kind == flow.CompletionRecovery || paths[0].Kind != flow.CompletionRecovery {
		t.Fatal("fixture must reuse original non-recovery Start with current recovery need", paths, err)
	}
	plan, err := rt.root.flow.PlanTaskCompletionRecovery(t.Context(), "project", "goal", "A")
	if err != nil || plan.PathReference != paths[0].Path.Reference || plan.SourceRun != source {
		t.Fatal("original Start did not permit current owner recovery check", plan, err)
	}
}

func assertExhaustedFlowObserveReplay(t *testing.T, peer *completionBridgePeer) {
	t.Helper()
	if peer.last.Disposition != flow.InvestigationCompletionRecovery {
		t.Fatal("exhaustion did not use bounded recovery", peer.last)
	}
	decision, err := peer.server.applyInvestigation(t.Context(), peer.last)
	if err != nil || decision.Action != "observe" || decision.Recovery != "" || !strings.Contains(decision.Reason, "owner=flow; condition=supported_completion_stage_and_dependency_identity_required") {
		t.Fatal("unsupported boundary did not preserve explicit owner blocker", decision, err)
	}
	replay, err := peer.server.applyInvestigation(t.Context(), peer.last)
	if err != nil || !reflect.DeepEqual(decision, replay) {
		t.Fatal("recovery replay changed", replay, err)
	}
	if peer.deliveries != 1 {
		t.Fatal("unchanged unsupported boundary retried", peer.deliveries)
	}
}
