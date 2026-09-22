//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestProjectCatalogWithdrawalContinuesAfterRefresh(t *testing.T) {
	f := productPipelineFixture(t)
	catalog := fixtureCurrentCatalog(t, f)
	installCatalogWithdrawal(t, f, catalog)
	bundle := publishCatalogRecoveryTask(t, f)
	original := waitCatalogRefusal(t, f, bundle)
	assertNoSyntheticSessionError(t, f, original)
	projection := localExecutionProjection(t, f, bundle.ID)
	assertCatalogWaitAction(t, projection, original)
	wake := sessionWakeCommand{Project: "project", Goal: bundle.ID, Task: bundle.Tasks[0].ID, CommandID: "resume-after-catalog-refresh", ResumeStopped: true,
		ExpectedRevision: bundle.Tasks[0].Graph.Revision, ExpectedScopeRevision: projection.Flow.Data.Scope.Revision, ExpectedControlRevision: projection.Flow.Data.Control.Revision}
	var configuration crew.ConfigRevision
	f.api(t, "/api/crew/current", localQuery{Project: "project"}, &configuration)
	if err := f.server.development.providerWakeReady(t.Context(), wake, configuration); !errors.Is(err, flow.ErrResumeDenied) {
		t.Fatal("unchanged unsupported catalog became a retry permission", err)
	}
	restored := catalog
	restored.Revision, restored.ObservedAt = "catalog-restored-for-task", time.Now().UTC()
	if err := insertFixtureCatalog(t.Context(), f, restored); err != nil {
		t.Fatal(err)
	}
	var accepted flow.ExecutionWakeReceipt
	f.api(t, "/api/development/wake", wake, &accepted)
	waitCatalogContinuationClaim(t, f, bundle, original)
	waitProductCompletion(t, f, bundle)
	detail, err := f.server.runtime.root.flow.QueryRunDetail(t.Context(), "project", bundle.ID, original)
	if err != nil || detail.Class != "parked" || detail.EffectState != "settled" || detail.Reason != "model_capability_options_unavailable" {
		t.Fatal("original no-send result was replaced", detail, err)
	}
	assertCatalogRecoveryKeptOriginalWork(t, f, bundle, original)
	var replay flow.ExecutionWakeReceipt
	f.api(t, "/api/development/wake", wake, &replay)
	if !reflect.DeepEqual(accepted, replay) {
		t.Fatal("wake response replay changed after completion", accepted, replay)
	}
}

func assertNoSyntheticSessionError(t *testing.T, f *sessionFixture, run string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		observation := f.server.development.observe()
		if observation.LastRun == run && observation.Active == 0 {
			if observation.LastError != "" {
				t.Fatal("settled provider refusal produced a synthetic session error", observation.LastError)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("session did not observe the settled provider refusal")
}

func assertCatalogWaitAction(t *testing.T, projection ExecutionProjection, original string) {
	t.Helper()
	for _, briefing := range projection.Briefings {
		for _, interruption := range briefing.Interruptions {
			if briefing.Run == original && interruption.Cause == "model_capability_options_unavailable" && interruption.Owner == "operator" && interruption.NextAction == "refresh_model_or_route_then_request_task_execution" {
				return
			}
		}
	}
	t.Fatal("catalog refusal lacked a concrete Task action", projection.Briefings)
}

func waitReplacementModelImplement(t *testing.T, f *sessionFixture, bundle flow.GoalBundle, model string) {
	t.Helper()
	var implement flow.NodeID
	for _, binding := range bundle.Tasks[0].Graph.Development.Nodes {
		if binding.Stage == flow.DevelopmentImplement {
			implement = binding.ID
		}
	}
	if implement == "" {
		t.Fatal("missing Implement node")
	}
	deadline := time.Now().Add(25 * time.Second)
	var latest string
	for time.Now().Before(deadline) {
		state, err := f.server.runtime.root.flow.QueryRuntime(t.Context(), "project", bundle.ID)
		if err != nil {
			t.Fatal(err)
		}
		latest = state.Nodes[implement].LatestRun
		if state.Nodes[implement].RunState == "succeeded" {
			manifest, err := f.server.runtime.agents.store.NodeRunManifest(t.Context(), "project", latest)
			var route struct{ Route struct{ Model string } }
			if err != nil || json.Unmarshal(manifest.Admission.Crew, &route) != nil || route.Route.Model != model {
				t.Fatal("continued Implementer ignored the new Role model", route.Route.Model, err)
			}
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	manifest, manifestErr := f.server.runtime.agents.store.NodeRunManifest(t.Context(), "project", latest)
	var route struct{ Route struct{ Model string } }
	_ = json.Unmarshal(manifest.Admission.Crew, &route)
	page, queryErr := f.server.runtime.agents.store.QueryExecutionRuns(t.Context(), "project", []string{latest}, 0, 10)
	t.Fatalf("replacement model did not finish Implement: route=%s manifest=%v studio=%+v query=%v session=%+v", route.Route.Model, manifestErr, page.Runs, queryErr, f.server.development.observe())
}

func TestProjectCatalogWithdrawalContinuesWithNewRoleModel(t *testing.T) {
	for _, beforeSelection := range []bool{false, true} {
		t.Run(fmt.Sprintf("before-selection-%t", beforeSelection), func(t *testing.T) {
			assertProjectCatalogReplacement(t, beforeSelection, crew.RoleImplementer)
		})
	}
}

func TestProjectUnsupportedSupervisorContinuesWithNewRoleModel(t *testing.T) {
	assertProjectCatalogReplacement(t, true, crew.RoleBudgetConductor)
}

func assertProjectCatalogReplacement(t *testing.T, beforeSelection bool, role crew.RoleID) {
	f := productPipelineFixture(t)
	originalCatalog := fixtureCurrentCatalog(t, f)
	if beforeSelection {
		expanded := originalCatalog
		expanded.Revision, expanded.ObservedAt = "catalog-before-worker-retirement", time.Now().UTC()
		retired := originalCatalog.Models[0]
		retired.ID = "retired-before-selection"
		expanded.Models = append(append([]studio.CatalogModel(nil), originalCatalog.Models...), retired)
		if err := insertFixtureCatalog(t.Context(), f, expanded); err != nil {
			t.Fatal(err)
		}
		var configuration crew.ConfigRevision
		f.api(t, "/api/crew/current", localQuery{Project: "project"}, &configuration)
		for i := range configuration.Routes {
			if configuration.Routes[i].Role == role {
				configuration.Routes[i].Model = "retired-before-selection"
			}
		}
		f.api(t, "/api/crew/publish", crew.PublishCommand{Project: configuration.Project, Command: "retire-initial-worker-route", ExpectedRevision: configuration.Revision, Registry: configuration.Registry, Contracts: configuration.Contracts, Routes: configuration.Routes}, nil)
		originalCatalog.Revision, originalCatalog.ObservedAt = "catalog-after-worker-retirement", time.Now().UTC()
		if err := insertFixtureCatalog(t.Context(), f, originalCatalog); err != nil {
			t.Fatal(err)
		}
	} else {
		installCatalogWithdrawal(t, f, originalCatalog)
	}
	bundle := publishCatalogRecoveryTask(t, f)
	original := waitCatalogRefusal(t, f, bundle)
	var current crew.ConfigRevision
	f.api(t, "/api/crew/current", localQuery{Project: "project"}, &current)
	var replacement crew.ConfigRevision
	raw, _ := json.Marshal(current)
	if json.Unmarshal(raw, &replacement) != nil {
		t.Fatal("clone current Crew configuration")
	}
	configured := false
	for i := range replacement.Routes {
		if replacement.Routes[i].Role == role {
			replacement.Routes[i].Model = "unsupported-model" // Supported by the newly observed catalog.
			configured = true
		}
	}
	if !configured {
		t.Fatal("missing current Implementer Role")
	}
	expanded := originalCatalog
	expanded.Revision, expanded.ObservedAt = "catalog-with-both-role-models", time.Now().UTC()
	replacementModel := originalCatalog.Models[0]
	replacementModel.ID = "unsupported-model"
	expanded.Models = append(append([]studio.CatalogModel(nil), originalCatalog.Models...), replacementModel)
	if err := insertFixtureCatalog(t.Context(), f, expanded); err != nil {
		t.Fatal(err)
	}
	changedAuthority := denyImplementerTool(t, replacement)
	f.api(t, "/api/crew/publish", crew.PublishCommand{Project: current.Project, Command: "change-route-and-authority", ExpectedRevision: current.Revision, Registry: changedAuthority.Registry, Contracts: changedAuthority.Contracts, Routes: changedAuthority.Routes}, nil)
	var rejected crew.ConfigRevision
	f.api(t, "/api/crew/current", localQuery{Project: "project"}, &rejected)
	projection := localExecutionProjection(t, f, bundle.ID)
	wake := sessionWakeCommand{Project: "project", Goal: bundle.ID, Task: bundle.Tasks[0].ID, CommandID: "resume-with-replacement-model", ResumeStopped: true,
		ExpectedRevision: bundle.Tasks[0].Graph.Revision, ExpectedScopeRevision: projection.Flow.Data.Scope.Revision, ExpectedControlRevision: projection.Flow.Data.Control.Revision}
	if err := f.server.development.providerWakeReady(t.Context(), wake, rejected); !errors.Is(err, flow.ErrResumeDenied) {
		t.Fatal("Crew authority change passed provider wake", err)
	}
	f.api(t, "/api/crew/publish", crew.PublishCommand{Project: current.Project, Command: "select-replacement-model", ExpectedRevision: rejected.Revision, Registry: replacement.Registry, Contracts: replacement.Contracts, Routes: replacement.Routes}, nil)
	f.api(t, "/api/development/wake", wake, nil)
	waitCatalogContinuationClaim(t, f, bundle, original)
	model := "unsupported-model"
	if role == crew.RoleBudgetConductor {
		model = originalCatalog.Models[0].ID
	}
	waitReplacementModelImplement(t, f, bundle, model)
	waitProductCompletion(t, f, bundle)
	assertCatalogRecoveryKeptOriginalWork(t, f, bundle, original)
}

func denyImplementerTool(t *testing.T, configuration crew.ConfigRevision) crew.ConfigRevision {
	t.Helper()
	raw, _ := json.Marshal(configuration)
	var changed crew.ConfigRevision
	if json.Unmarshal(raw, &changed) != nil {
		t.Fatal("clone replacement Crew configuration")
	}
	for i := range changed.Registry.Agents {
		agent := &changed.Registry.Agents[i]
		if agent.Role == crew.RoleImplementer && len(agent.Tools.ToolCatalog) != 0 {
			agent.Tools.Authority.Deny = append(agent.Tools.Authority.Deny, agent.Tools.ToolCatalog[0])
			return changed
		}
	}
	t.Fatal("missing Implementer Tool authority")
	return crew.ConfigRevision{}
}

func TestProjectCatalogWithdrawalAfterToolDoesNotRepeatEffect(t *testing.T) {
	for _, beforeSelection := range []bool{false, true} {
		t.Run(fmt.Sprintf("before-selection-%t", beforeSelection), func(t *testing.T) {
			assertProjectCatalogAfterTool(t, beforeSelection)
		})
	}
}

func assertProjectCatalogAfterTool(t *testing.T, beforeSelection bool) {
	f := productPipelineFixture(t)
	catalog := fixtureCurrentCatalog(t, f)
	if beforeSelection {
		installCatalogWithdrawalAfterResponse(t, f, catalog)
	} else {
		installCatalogWithdrawalAt(t, f, catalog, "-inv-2")
	}
	bundle := publishCatalogRecoveryTask(t, f)
	original := waitCatalogRefusal(t, f, bundle)
	originalManifest, err := f.server.runtime.agents.store.NodeRunManifest(t.Context(), "project", original)
	if err != nil {
		t.Fatal(err)
	}
	var beforeTools int
	if err = f.server.runtime.database.QueryRow(`SELECT count(*) FROM studio_tool_calls WHERE run_id=?`, originalManifest.ID).Scan(&beforeTools); err != nil || beforeTools != 1 {
		t.Fatal("first Tool effect missing", beforeTools, err)
	}
	beforeReceipt := persistedToolReceipt(t, f, originalManifest.ID)
	beforeBudget := persistedRunBudget(t, f, originalManifest.ID)
	restored := catalog
	restored.Revision, restored.ObservedAt = "catalog-restored-after-tool", time.Now().UTC()
	if err = insertFixtureCatalog(t.Context(), f, restored); err != nil {
		t.Fatal(err)
	}
	projection := localExecutionProjection(t, f, bundle.ID)
	wake := sessionWakeCommand{Project: "project", Goal: bundle.ID, Task: bundle.Tasks[0].ID, CommandID: "resume-after-tool-catalog-refresh", ResumeStopped: true,
		ExpectedRevision: bundle.Tasks[0].Graph.Revision, ExpectedScopeRevision: projection.Flow.Data.Scope.Revision, ExpectedControlRevision: projection.Flow.Data.Control.Revision}
	f.api(t, "/api/development/wake", wake, nil)
	waitCatalogContinuationClaim(t, f, bundle, original)
	waitProductCompletion(t, f, bundle)
	var totalTools int
	if err = f.server.runtime.database.QueryRow(`SELECT count(*) FROM studio_tool_calls`).Scan(&totalTools); err != nil || totalTools != beforeTools {
		t.Fatal("catalog recovery repeated completed Tool effects", beforeTools, totalTools, err)
	}
	assertCatalogRecoveryAccounting(t, f, bundle, originalManifest, beforeReceipt, beforeBudget)
	assertRecoveredImplementWorkspace(t, f, bundle, originalManifest.Admission.Execution.Workspace, original)
}

func installCatalogWithdrawalAfterResponse(t *testing.T, f *sessionFixture, catalog studio.CatalogObservation) {
	t.Helper()
	var once sync.Once
	model := httptest.NewServer(projectBudgetModel(t, func(w http.ResponseWriter, r *http.Request) {
		f.model(w, r)
		once.Do(func() {
			catalog.Revision, catalog.ObservedAt = "catalog-withdrawn-after-response", time.Now().UTC()
			catalog.Models = append([]studio.CatalogModel(nil), catalog.Models...)
			catalog.Models[0].ID = "unsupported-model"
			if err := insertFixtureCatalog(r.Context(), f, catalog); err != nil {
				t.Error(err)
			}
		})
	}, nil))
	t.Cleanup(model.Close)
	studio.UseCodexFixtureTransport(f.server.runtime.agents.store, &http.Client{Transport: developmentWire{newProductionWireFixture(t), model.Client(), model.URL}})
	f.server.runtime.agents = newAgentRuntime(f.server.runtime.root)
}

type toolReceiptBytes struct {
	call                     string
	request, receipt, source []byte
}

func persistedToolReceipt(t *testing.T, f *sessionFixture, run studio.AgentRunID) toolReceiptBytes {
	t.Helper()
	var receipt toolReceiptBytes
	if err := f.server.runtime.database.QueryRow(`SELECT call_id,request_digest,receipt,COALESCE(source,X'') FROM studio_tool_calls WHERE run_id=?`, run).Scan(&receipt.call, &receipt.request, &receipt.receipt, &receipt.source); err != nil {
		t.Fatal(err)
	}
	return receipt
}

func persistedRunBudget(t *testing.T, f *sessionFixture, run studio.AgentRunID) studio.BudgetSummary {
	t.Helper()
	var raw []byte
	if err := f.server.runtime.database.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, run).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var summary studio.BudgetSummary
	if json.Unmarshal(raw, &summary) != nil {
		t.Fatal("decode persisted Run budget")
	}
	return summary
}

func assertCatalogRecoveryAccounting(t *testing.T, f *sessionFixture, bundle flow.GoalBundle, old studio.RunManifest, receipt toolReceiptBytes, before studio.BudgetSummary) {
	t.Helper()
	afterReceipt := persistedToolReceipt(t, f, old.ID)
	if receipt.call != afterReceipt.call || !bytes.Equal(receipt.request, afterReceipt.request) || !bytes.Equal(receipt.receipt, afterReceipt.receipt) || !bytes.Equal(receipt.source, afterReceipt.source) {
		t.Fatal("catalog recovery changed the original Tool receipt bytes")
	}
	current := recoveredImplementManifest(t, f, bundle)
	if current.Admission.Budget.PreviousRun != old.ID {
		t.Fatal("catalog recovery lost the budget predecessor", current.Admission.Budget.PreviousRun)
	}
	after := persistedRunBudget(t, f, current.ID)
	if !preservedBudgetLineage(before, after) {
		t.Fatal("catalog recovery reset usage or settlement lineage", before, after)
	}
}

func recoveredImplementManifest(t *testing.T, f *sessionFixture, bundle flow.GoalBundle) studio.RunManifest {
	t.Helper()
	state, err := f.server.runtime.root.flow.QueryRuntime(t.Context(), "project", bundle.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, binding := range bundle.Tasks[0].Graph.Development.Nodes {
		if binding.Stage != flow.DevelopmentImplement {
			continue
		}
		current, err := f.server.runtime.agents.store.NodeRunManifest(t.Context(), "project", state.Nodes[binding.ID].LatestRun)
		if err != nil {
			t.Fatal(err)
		}
		return current
	}
	t.Fatal("missing recovered Implement")
	return studio.RunManifest{}
}

func preservedBudgetLineage(before, after studio.BudgetSummary) bool {
	if after.Identity != before.Identity || after.Steps <= before.Steps || len(after.InvocationMeters) <= len(before.InvocationMeters) {
		return false
	}
	if len(after.InvocationSettlements) < len(before.InvocationSettlements) || len(after.SettlementActions) < len(before.SettlementActions) {
		return false
	}
	return reflect.DeepEqual(after.InvocationMeters[:len(before.InvocationMeters)], before.InvocationMeters) &&
		reflect.DeepEqual(after.InvocationSettlements[:len(before.InvocationSettlements)], before.InvocationSettlements) &&
		reflect.DeepEqual(after.SettlementActions[:len(before.SettlementActions)], before.SettlementActions) && len(after.SettlementUnsettled) == 0
}

func assertRecoveredImplementWorkspace(t *testing.T, f *sessionFixture, bundle flow.GoalBundle, workspace, original string) {
	t.Helper()
	state, err := f.server.runtime.root.flow.QueryRuntime(t.Context(), "project", bundle.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, binding := range bundle.Tasks[0].Graph.Development.Nodes {
		if binding.Stage != flow.DevelopmentImplement {
			continue
		}
		current := state.Nodes[binding.ID].LatestRun
		manifest, err := f.server.runtime.agents.store.NodeRunManifest(t.Context(), "project", current)
		if err != nil || current == original || manifest.Admission.Execution.Workspace != workspace {
			t.Fatal("catalog recovery replaced the existing workspace", current, err)
		}
		return
	}
	t.Fatal("missing recovered Implement")
}

func assertCatalogRecoveryKeptOriginalWork(t *testing.T, f *sessionFixture, bundle flow.GoalBundle, original string) {
	t.Helper()
	old, err := f.server.runtime.agents.store.NodeRunManifest(t.Context(), "project", original)
	if err != nil {
		t.Fatal(err)
	}
	var workerIntents, tools int
	err = f.server.runtime.database.QueryRow(`SELECT count(*) FROM studio_http_intents WHERE run_id=? AND json_extract(evidence,'$.OAuth.Request.ID') NOT LIKE 'supervisor-%'`, old.ID).Scan(&workerIntents)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.server.runtime.database.QueryRow(`SELECT count(*) FROM studio_tool_calls WHERE run_id=?`, old.ID).Scan(&tools); err != nil || workerIntents != 0 || tools != 0 {
		t.Fatal("the refused call created worker sends or Tool effects", workerIntents, tools, err)
	}
	state, err := f.server.runtime.root.flow.QueryRuntime(t.Context(), "project", bundle.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, binding := range bundle.Tasks[0].Graph.Development.Nodes {
		if binding.Stage != flow.DevelopmentImplement {
			continue
		}
		current := state.Nodes[binding.ID].LatestRun
		continued, err := f.server.runtime.agents.store.NodeRunManifest(t.Context(), "project", current)
		if err != nil || current == original || continued.Admission.Execution.Workspace != old.Admission.Execution.Workspace {
			t.Fatal("new work did not reuse the original workspace", current, err)
		}
		return
	}
	t.Fatal("missing Implement node after recovery")
}

func waitCatalogContinuationClaim(t *testing.T, f *sessionFixture, bundle flow.GoalBundle, original string) {
	t.Helper()
	deadline := time.Now().Add(45 * time.Second)
	for time.Now().Before(deadline) {
		state, err := f.server.runtime.root.flow.QueryRuntime(t.Context(), "project", bundle.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, binding := range bundle.Tasks[0].Graph.Development.Nodes {
			if binding.Stage == flow.DevelopmentImplement && state.Nodes[binding.ID].LatestRun != original && f.server.development.observe().LastError == "" {
				return
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("catalog repair did not reach a fresh Implement claim", f.server.development.observe())
}

func fixtureCurrentCatalog(t *testing.T, f *sessionFixture) studio.CatalogObservation {
	t.Helper()
	var raw []byte
	if err := f.server.runtime.database.QueryRow(`SELECT evidence FROM studio_observations WHERE kind='catalog' ORDER BY rowid DESC LIMIT 1`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var catalog studio.CatalogObservation
	if err := json.Unmarshal(raw, &catalog); err != nil {
		t.Fatal(err)
	}
	return catalog
}

func insertFixtureCatalog(ctx context.Context, f *sessionFixture, catalog studio.CatalogObservation) error {
	raw, err := json.Marshal(catalog)
	if err != nil {
		return err
	}
	_, err = f.server.runtime.database.ExecContext(ctx, `INSERT INTO studio_observations(kind,revision,evidence) VALUES('catalog',?,?)`, catalog.Revision, raw)
	return err
}

func installCatalogWithdrawal(t *testing.T, f *sessionFixture, original studio.CatalogObservation) {
	installCatalogWithdrawalAt(t, f, original, "-inv-1")
}

func installCatalogWithdrawalAt(t *testing.T, f *sessionFixture, original studio.CatalogObservation, invocationSuffix string) {
	t.Helper()
	port := selectionReservationPort(f.server.runtime.root.flow)
	reserve := port.Reserve
	var once sync.Once
	var injectionErr error
	port.Reserve = func(ctx context.Context, binding studio.CallBinding, claim studio.CallExecutionClaim) (studio.ReservationResult, error) {
		if !strings.HasPrefix(binding.Invocation, "supervisor-") && strings.HasSuffix(binding.Invocation, invocationSuffix) {
			once.Do(func() {
				withdrawn := original
				withdrawn.Revision, withdrawn.ObservedAt = "catalog-withdrawn-before-send", time.Now().UTC()
				withdrawn.Models = append([]studio.CatalogModel(nil), original.Models...)
				withdrawn.Models[0].ID = "unsupported-model"
				injectionErr = insertFixtureCatalog(ctx, f, withdrawn)
			})
		}
		if injectionErr != nil {
			return studio.ReservationResult{}, injectionErr
		}
		return reserve(ctx, binding, claim)
	}
	f.server.runtime.agents.executor = studio.NewAgentExecutor(f.server.runtime.agents.store, port)
}

func publishCatalogRecoveryTask(t *testing.T, f *sessionFixture) flow.GoalBundle {
	t.Helper()
	draft := GoalDraft{Project: "project", RegistrationKey: strings.Repeat("bc", 32), Title: "Recover catalog refusal", Template: "development", Tasks: []GoalDraftTask{{Title: "finish work", Content: "write a source record and publish after review"}}}
	f.api(t, "/api/authoring/publish", draft, nil)
	f.api(t, "/api/flow/policy", flow.UpdateExecutionPolicyCommand{Project: "project", CommandID: "catalog-recovery-policy", Limits: flow.ExecutionLimits{Concurrency: 1}, Reason: "fixture"}, nil)
	var preview flow.ExecutionScopePreview
	f.api(t, "/api/flow/scope/preview", localScopePreview{Project: "project", Selection: flow.ExecutionScopeSelection{Mode: flow.ScopeProject}}, &preview)
	f.api(t, "/api/flow/scope/approve", localScopeApproval{Project: "project", CommandID: "catalog-recovery-scope", Selection: preview.Selection, ExpectedGraphs: preview.Graphs, PreviewDigest: preview.CandidateDigest}, nil)
	var list flow.TaskListProjection
	f.api(t, "/api/flow/tasks/query", localQuery{Project: "project"}, &list)
	return list.Goals[0].Bundle
}

func waitCatalogRefusal(t *testing.T, f *sessionFixture, bundle flow.GoalBundle) string {
	t.Helper()
	deadline := time.Now().Add(75 * time.Second)
	for time.Now().Before(deadline) {
		state, err := f.server.runtime.root.flow.QueryRuntime(t.Context(), "project", bundle.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, binding := range bundle.Tasks[0].Graph.Development.Nodes {
			if binding.Stage != flow.DevelopmentImplement {
				continue
			}
			node := state.Nodes[binding.ID]
			if node.RunState != "suspended" {
				continue
			}
			detail, err := f.server.runtime.root.flow.QueryRunDetail(t.Context(), "project", bundle.ID, node.LatestRun)
			if err != nil {
				t.Fatal(err)
			}
			if detail.Reason == "model_capability_options_unavailable" {
				return node.LatestRun
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("catalog refusal did not reach a durable parked result")
	return ""
}

func localExecutionProjection(t *testing.T, f *sessionFixture, goal flow.GoalID) ExecutionProjection {
	t.Helper()
	var projection ExecutionProjection
	f.api(t, "/api/execution/query", ExecutionProjectionRequest{Project: "project", Goal: goal, Limit: 100}, &projection)
	if projection.Flow.Data == nil {
		t.Fatal("missing Flow execution projection")
	}
	return projection
}
