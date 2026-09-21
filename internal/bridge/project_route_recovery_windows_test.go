//go:build theora_fixture && windows

package bridge

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestProjectMissingRoleRouteContinuesAfterConfiguration(t *testing.T) {
	f := productPipelineFixture(t)
	bundle, routes, missing := setupMissingRoleRouteTask(t, f)
	original := awaitMissingRoleRouteStop(t, f, bundle)
	projection := assertMissingRoleRouteAction(t, f, bundle, original)
	requestMissingRoleRouteWake(t, f, bundle, projection, missing, routes)
	waitProductCompletion(t, f, bundle)
	stopped, err := f.server.runtime.root.flow.QueryRunDetail(context.Background(), "project", bundle.ID, original)
	if err != nil || stopped.Class != "parked" || stopped.EffectState != "settled" || stopped.Reason != "crew_configuration_required" {
		t.Fatal("original no-start result was changed", stopped, err)
	}
	if _, err := f.server.runtime.root.flow.ReadExecutionOperationSource(context.Background(), "project", original, "workspace"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("preflight denial invented a workspace effect", err)
	}
}

func setupMissingRoleRouteTask(t *testing.T, f *sessionFixture) (flow.GoalBundle, []crew.RoleRoutePreference, crew.ConfigRevision) {
	t.Helper()
	var current crew.ConfigRevision
	f.api(t, "/api/crew/current", localQuery{Project: "project"}, &current)
	routes := slices.Clone(current.Routes)
	without := slices.DeleteFunc(slices.Clone(routes), func(route crew.RoleRoutePreference) bool { return route.Role == crew.RoleImplementer })
	if len(without) == len(routes) {
		t.Fatal("fixture has no Implementer route")
	}
	update := crew.PublishCommand{Project: current.Project, Command: "remove-implementer-route", ExpectedRevision: current.Revision, Registry: current.Registry, Contracts: current.Contracts, Routes: without}
	var missing crew.ConfigRevision
	f.api(t, "/api/crew/publish", update, &missing)
	draft := GoalDraft{Project: "project", RegistrationKey: strings.Repeat("ab", 32), Title: "Recover missing route", Template: "development", Tasks: []GoalDraftTask{{Title: "finish work", Content: "write a source record and publish after review"}}}
	f.api(t, "/api/authoring/publish", draft, nil)
	f.api(t, "/api/flow/policy", flow.UpdateExecutionPolicyCommand{Project: "project", CommandID: "route-recovery-policy", Limits: flow.ExecutionLimits{Concurrency: 1}, Reason: "fixture"}, nil)
	var preview flow.ExecutionScopePreview
	f.api(t, "/api/flow/scope/preview", localScopePreview{Project: "project", Selection: flow.ExecutionScopeSelection{Mode: flow.ScopeProject}}, &preview)
	f.api(t, "/api/flow/scope/approve", localScopeApproval{Project: "project", CommandID: "route-recovery-scope", Selection: preview.Selection, ExpectedGraphs: preview.Graphs, PreviewDigest: preview.CandidateDigest}, nil)
	var list flow.TaskListProjection
	f.api(t, "/api/flow/tasks/query", localQuery{Project: "project"}, &list)
	return list.Goals[0].Bundle, routes, missing
}

func awaitMissingRoleRouteStop(t *testing.T, f *sessionFixture, bundle flow.GoalBundle) string {
	t.Helper()
	var original string
	deadline := time.Now().Add(45 * time.Second)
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
			if node.RunState == "suspended" {
				original = node.LatestRun
			}
		}
		if original != "" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if original == "" {
		t.Fatal("missing route did not produce a durable stopped Run")
	}
	if _, err := f.server.runtime.agents.store.NodeRunManifest(t.Context(), "project", original); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("missing route started model work", err)
	}
	return original
}

func assertMissingRoleRouteAction(t *testing.T, f *sessionFixture, bundle flow.GoalBundle, original string) ExecutionProjection {
	t.Helper()
	var projection ExecutionProjection
	f.api(t, "/api/execution/query", ExecutionProjectionRequest{Project: "project", Goal: bundle.ID, Limit: 100}, &projection)
	if projection.Flow.Data == nil {
		t.Fatal("missing Flow wake authority")
	}
	identified := false
	for _, briefing := range projection.Briefings {
		for _, interruption := range briefing.Interruptions {
			if briefing.Run == original && interruption.Cause == "crew_configuration_required" && interruption.Owner == "operator" && interruption.NextAction == "configure_role_then_request_task_execution" && interruption.Wake.Kind == "crew_configuration_changed" {
				identified = true
			}
		}
	}
	if !identified {
		t.Fatal("missing Role route was not actionable in the product briefing", projection.Briefings)
	}
	return projection
}

func requestMissingRoleRouteWake(t *testing.T, f *sessionFixture, bundle flow.GoalBundle, projection ExecutionProjection, missing crew.ConfigRevision, routes []crew.RoleRoutePreference) {
	t.Helper()
	currentCrew := &flow.CrewConfigurationStop{Revision: missing.Revision, Digest: [32]byte(missing.Digest)}
	tooEarly := flow.ExecutionWakeCommand{Project: "project", Goal: bundle.ID, Task: bundle.Tasks[0].ID, CommandID: "unchanged-role-wake", CurrentCrew: currentCrew,
		ExpectedRevision: bundle.Tasks[0].Graph.Revision, ExpectedScopeRevision: projection.Flow.Data.Scope.Revision, ExpectedControlRevision: projection.Flow.Data.Control.Revision}
	if _, err := f.server.runtime.root.flow.RequestExecutionWake(t.Context(), f.server.handler.flowCaller(), tooEarly); !errors.Is(err, flow.ErrResumeDenied) {
		t.Fatal("unchanged Role route reopened the same failure", err)
	}
	update := crew.PublishCommand{Project: missing.Project, Command: "restore-implementer-route", ExpectedRevision: missing.Revision, Registry: missing.Registry, Contracts: missing.Contracts, Routes: routes}
	f.api(t, "/api/crew/publish", update, nil)
	wake := sessionWakeCommand{Project: "project", Goal: bundle.ID, Task: bundle.Tasks[0].ID, CommandID: "resume-after-route-repair", ResumeStopped: true,
		ExpectedRevision: bundle.Tasks[0].Graph.Revision, ExpectedScopeRevision: projection.Flow.Data.Scope.Revision, ExpectedControlRevision: projection.Flow.Data.Control.Revision}
	f.api(t, "/api/development/wake", wake, nil)
	deadline := time.Now().Add(45 * time.Second)
	for time.Now().Before(deadline) && f.server.development.observe().LastError != "" {
		time.Sleep(20 * time.Millisecond)
	}
	if f.server.development.observe().LastError != "" {
		t.Fatal("repaired Role route did not enter a new execution", f.server.development.observe())
	}
}
