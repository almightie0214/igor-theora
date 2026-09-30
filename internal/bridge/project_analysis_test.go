package bridge

import (
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestOrdinaryProjectAnalysisUsesRegisteredConductorAndTaskScope(t *testing.T) {
	graph, current, p := analysisBindingFixture(t)
	out, err := projectAnalysisBindings(current.Project, p, flow.Task{ID: "task", Workflow: graph}, DevelopmentTaskConfig{Goal: "g", Task: "task"})
	if err != nil {
		t.Fatal(err)
	}
	b, ok := configuredSessionBinding(out, graph, graph.Units[len(graph.Units)-1])
	if !ok || !b.AutoCrew || b.Crew.Agent != "" || len(b.Crew.Tools) != 0 || b.Outcome != "analyzed" || b.BudgetConductor == nil || b.Budget.Allocation == nil {
		t.Fatal("analysis binding bypassed existing Role/budget path", b)
	}
	resources := sessionResources(b)
	if b.Execution.ScopeDigest == ([32]byte{}) {
		t.Fatal("registered Conductor cannot admit an unbound execution scope")
	}
	if len(resources.WritePaths) != 1 || resources.WritePaths[0] != b.Execution.Scratch || len(resources.EffectKeys) != 0 || len(resources.OperationKeys) != 0 {
		t.Fatal("analysis held repository-wide resources", resources)
	}
}

func TestAnalysisScopeTracksImmutableConflict(t *testing.T) {
	graph, current, p := analysisBindingFixture(t)
	bind := func() [32]byte {
		out, err := projectAnalysisBindings(current.Project, p, flow.Task{ID: "task", Workflow: graph}, DevelopmentTaskConfig{Goal: "g", Task: "task"})
		if err != nil {
			t.Fatal(err)
		}
		return out.Units["analysis"].Execution.ScopeDigest
	}
	before := bind()
	if bind() != before {
		t.Fatal("unchanged analysis scope changed identity")
	}
	graph.Units[len(graph.Units)-1].Investigation.Source.Conflict.Identity = "new-conflict"
	if bind() == before {
		t.Fatal("different immutable source reused execution scope")
	}
}

func analysisBindingFixture(t *testing.T) (flow.WorkflowSpecification, crew.ConfigRevision, *ProjectDevelopmentConfig) {
	t.Helper()
	graph := authoringDevelopmentWorkflow("task", "target")
	if graph.Development.ConflictAnalysis == nil {
		t.Fatal("ordinary registration omitted conflict analysis policy")
	}
	policy := graph.Development.ConflictAnalysis
	source := flow.InvestigationSource{Project: "p", Goal: "g", Task: "task", Run: "source-run", Incident: "source", Conflict: &flow.IntegrationConflictNotification{Identity: "source", Project: "p", Goal: "g", Task: "task"}}
	graph.Units = append(graph.Units, flow.WorkUnit{ID: "analysis", ExecutorKey: policy.ExecutorKey, Investigation: &flow.InvestigationMaterial{Source: source, Generation: 1}})
	current := crew.ConfigRevision{Project: "p", Revision: 1, Registry: crew.Registry{Roles: crew.DefaultRoles(), Agents: []crew.Agent{{ID: "conductor", Role: crew.RoleConductor}, {ID: "implementer", Role: crew.RoleImplementer}}}}
	p := &ProjectDevelopmentConfig{WorktreeRoot: t.TempDir(), ScratchRoot: t.TempDir()}
	return graph, current, p
}

func TestMissingConductorBindingRetainsExactScope(t *testing.T) {
	graph, current, p := analysisBindingFixture(t)
	out, err := projectAnalysisBindings(current.Project, p, flow.Task{ID: "task", Workflow: graph}, DevelopmentTaskConfig{Goal: "g", Task: "task"})
	if err != nil {
		t.Fatal(err)
	}
	resources := sessionResources(out.Units["analysis"])
	current.Registry.Agents = current.Registry.Agents[1:]
	missing, err := projectAnalysisBindings(current.Project, p, flow.Task{ID: "task", Workflow: graph}, DevelopmentTaskConfig{Goal: "g", Task: "task"})
	failed, ok := missing.Units["analysis"]
	if err != nil || !ok || !failed.AutoCrew || failed.AdmissionError != nil || failed.Crew.Agent != "" || !reflect.DeepEqual(sessionResources(failed), resources) {
		t.Fatal("missing Conductor lost scope or acquired fallback authority", failed, err)
	}
}

func TestAnalysisPolicyRequiresConfiguredIntegrationGitTargetKey(t *testing.T) {
	if _, problems := authorGoal(authoringDraft(), "", "policy-v1"); len(problems) == 0 {
		t.Fatal("unconfigured host registered development execution")
	}
}
