package bridge

import (
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestOrdinaryProjectAnalysisUsesRegisteredConductorAndTaskScope(t *testing.T) {
	graph := authoringDevelopmentGraph("task", "target")
	if graph.Development.ConflictAnalysis == nil {
		t.Fatal("ordinary registration omitted conflict analysis policy")
	}
	policy := graph.Development.ConflictAnalysis
	graph.Nodes = append(graph.Nodes, flow.Node{ID: "analysis", ExecutorKey: policy.ExecutorKey, ConflictAnalysis: &flow.ConflictAnalysisMaterial{BudgetReference: policy.BudgetReference, Source: flow.IntegrationConflictNotification{Project: "p", Goal: "g", Task: "task"}}})
	current := crew.ConfigRevision{Project: "p", Revision: 1, Registry: crew.Registry{Roles: crew.DefaultRoles(), Agents: []crew.Agent{{ID: "conductor", Role: crew.RoleConductor}, {ID: "implementer", Role: crew.RoleImplementer}}}}
	p := &ProjectDevelopmentConfig{WorktreeRoot: t.TempDir(), ScratchRoot: t.TempDir()}
	out, err := projectAnalysisBindings(current, p, flow.Task{ID: "task", Graph: graph}, DevelopmentTaskConfig{Goal: "g", Task: "task"})
	if err != nil {
		t.Fatal(err)
	}
	b, ok := configuredSessionBinding(out, graph, graph.Nodes[len(graph.Nodes)-1])
	if !ok || b.Crew.Agent != "conductor" || len(b.Crew.Tools) != 0 || b.Outcome != "analyzed" || b.BudgetConductor == nil || b.Budget.Allocation == nil {
		t.Fatal("analysis binding bypassed existing Role/budget path", b)
	}
	resources := sessionResources(b)
	if len(resources.WritePaths) != 1 || resources.WritePaths[0] != b.Execution.Scratch || len(resources.EffectKeys) != 0 || len(resources.OperationKeys) != 0 {
		t.Fatal("analysis held repository-wide resources", resources)
	}
	current.Registry.Agents = current.Registry.Agents[1:]
	missing, err := projectAnalysisBindings(current, p, flow.Task{ID: "task", Graph: graph}, DevelopmentTaskConfig{Goal: "g", Task: "task"})
	if err != nil || len(missing.Nodes) != 0 {
		t.Fatal("missing Conductor substituted or blocked independent Tasks", err)
	}
}

func TestAnalysisPolicyRequiresConfiguredIntegrationTarget(t *testing.T) {
	if authoringDevelopmentGraph("task", "").Development.ConflictAnalysis != nil {
		t.Fatal("read-only host supplied execution policy")
	}
}
