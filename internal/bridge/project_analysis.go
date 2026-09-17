package bridge

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/almightie0214/igor-theora/internal/budgetplan"
	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// Conflict analysis is ordinary Flow-dispatched work using the registered
// Conductor. It receives the immutable claim evidence and no filesystem/process
// Tools; absence of needed source detail must remain a limitation in its advice.
func projectAnalysisBindings(projectKey crew.ProjectKey, p *ProjectDevelopmentConfig, task flow.Task, out DevelopmentTaskConfig) (DevelopmentTaskConfig, error) {
	for _, node := range task.Graph.Nodes {
		material, project, goal, sourceTask, budget := analysisBindingMaterial(node, task.Graph)
		if material == nil {
			continue
		}
		policy := task.Graph.Development.ConflictAnalysis
		if policy == nil || node.ExecutorKey != policy.ExecutorKey || project != flow.ProjectKey(projectKey) || sourceTask != task.ID || goal != out.Goal || budget != policy.BudgetReference {
			return out, flow.ErrConflictAnalysis
		}

		if out.Nodes == nil {
			out.Nodes = map[flow.NodeID]AgentBinding{}
		}
		binding, err := newProjectAnalysisBinding(projectKey, p, out.Goal, task.ID, node, material, budget)
		if err != nil {
			return out, err
		}
		out.Nodes[node.ID] = binding
	}
	return out, nil
}

func projectAnalysisCandidate(projectKey crew.ProjectKey, p *ProjectDevelopmentConfig, work flow.WorkRequirement) (AgentBinding, error) {
	node := work.Material.Node
	var material any
	var project flow.ProjectKey
	var goal flow.GoalID
	var task flow.TaskID
	switch {
	case node.Investigation != nil:
		material = node.Investigation
		project, goal, task = node.Investigation.Source.Project, node.Investigation.Source.Goal, node.Investigation.Source.Task
	case node.ConflictAnalysis != nil:
		material = node.ConflictAnalysis
		project, goal, task = node.ConflictAnalysis.Source.Project, node.ConflictAnalysis.Source.Goal, node.ConflictAnalysis.Source.Task
	case node.PrerequisiteAnalysis != nil:
		material = node.PrerequisiteAnalysis
		project, goal, task = node.PrerequisiteAnalysis.Source.Project, node.PrerequisiteAnalysis.Source.Goal, node.PrerequisiteAnalysis.Source.Task
	default:
		return AgentBinding{}, flow.ErrConflictAnalysis
	}
	if work.Work.Role != string(crew.RoleConductor) || work.Work.Output != "repair_proposal" || work.Work.BudgetReference == "" ||
		project != work.Request.Project || goal != work.Request.Goal || task != work.Request.Task {
		return AgentBinding{}, flow.ErrConflictAnalysis
	}
	return newProjectAnalysisBinding(projectKey, p, goal, task, node, material, work.Work.BudgetReference)
}

func newProjectAnalysisBinding(projectKey crew.ProjectKey, p *ProjectDevelopmentConfig, goal flow.GoalID, task flow.TaskID, node flow.Node, material any, budget string) (AgentBinding, error) {
	paths, err := studio.PlanTaskPaths(p.WorktreeRoot, p.ScratchRoot, string(projectKey), string(goal), string(task))
	if err != nil {
		return AgentBinding{}, err
	}
	execution := studio.ExecutionScope{Workspace: paths.Scratch, Scratch: paths.Scratch}
	if node.Investigation != nil {
		// Read-only investigation gets a separate scratch allocation so a
		// protected source workspace/scratch cannot create a recovery deadlock.
		id := sha256.Sum256([]byte(node.ID))
		execution.Scratch = paths.Scratch + fmt.Sprintf("-investigation-%x", id[:8])
		execution.Workspace = execution.Scratch
	}
	raw, err := json.Marshal(struct {
		Project   crew.ProjectKey
		Goal      flow.GoalID
		Task      flow.TaskID
		Node      flow.NodeID
		Material  any
		Execution studio.ExecutionScope
	}{projectKey, goal, task, node.ID, material, execution})
	if err != nil {
		return AgentBinding{}, err
	}
	execution.ScopeDigest = sha256.Sum256(raw)
	// Scope coverage precedes executor admission. Keep the precise Task scope
	// even when no Conductor exists, then fail only the fresh claimed Run.
	return AgentBinding{ExecutorKey: node.ExecutorKey, AutoCrew: true,
		Crew:      crew.ResolveRequest{Project: projectKey},
		Execution: execution, ContextView: "conflict-analysis",
		Budget:          studio.BudgetSnapshot{Source: budget, Allocation: &budgetplan.Policy{Reference: budget}},
		BudgetConductor: &crew.ResolveRequest{Project: projectKey},
		Progress:        studio.ProgressPolicy{Revision: "project-progress", WindowSteps: 10},
		Output:          flow.Port{Name: "repair_proposal", Type: "repair_proposal"}, Outcome: "analyzed"}, nil
}

func analysisBindingMaterial(node flow.Node, g flow.ExecutionGraph) (any, flow.ProjectKey, flow.GoalID, flow.TaskID, string) {
	if m := node.Investigation; m != nil && g.Development != nil && g.Development.ConflictAnalysis != nil {
		return m, m.Source.Project, m.Source.Goal, m.Source.Task, g.Development.ConflictAnalysis.BudgetReference
	}
	if m := node.ConflictAnalysis; m != nil {
		return m, m.Source.Project, m.Source.Goal, m.Source.Task, m.BudgetReference
	}
	if m := node.PrerequisiteAnalysis; m != nil && g.Development != nil && g.Development.ConflictAnalysis != nil {
		return m, m.Source.Project, m.Source.Goal, m.Source.Task, g.Development.ConflictAnalysis.BudgetReference
	}
	return nil, "", "", "", ""
}
