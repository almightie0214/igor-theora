package bridge

import (
	"crypto/sha256"
	"encoding/json"
	"github.com/almightie0214/igor-theora/internal/budgetplan"
	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// Conflict analysis is ordinary Flow-dispatched work using the registered
// Conductor. It receives the immutable claim evidence and no filesystem/process
// Tools; absence of needed source detail must remain a limitation in its advice.
func projectAnalysisBindings(current crew.ConfigRevision, p *ProjectDevelopmentConfig, task flow.Task, out DevelopmentTaskConfig) (DevelopmentTaskConfig, error) {
	for _, node := range task.Graph.Nodes {
		material := node.ConflictAnalysis
		if material == nil {
			continue
		}
		policy := task.Graph.Development.ConflictAnalysis
		if policy == nil || node.ExecutorKey != policy.ExecutorKey || material.Source.Project != flow.ProjectKey(current.Project) || material.Source.Task != task.ID || material.Source.Goal != out.Goal || material.BudgetReference != policy.BudgetReference {
			return out, flow.ErrConflictAnalysis
		}
		agent, admissionErr := crew.SelectRoleAgent(current.Registry, crew.RoleConductor)
		paths, err := studio.PlanTaskPaths(p.WorktreeRoot, p.ScratchRoot, string(current.Project), string(out.Goal), string(task.ID))
		if err != nil {
			return out, err
		}
		if out.Nodes == nil {
			out.Nodes = map[flow.NodeID]AgentBinding{}
		}
		execution := studio.ExecutionScope{Workspace: paths.Scratch, Scratch: paths.Scratch}
		raw, err := json.Marshal(struct {
			Project   crew.ProjectKey
			Goal      flow.GoalID
			Task      flow.TaskID
			Node      flow.NodeID
			Material  *flow.ConflictAnalysisMaterial
			Execution studio.ExecutionScope
		}{current.Project, out.Goal, task.ID, node.ID, material, execution})
		if err != nil {
			return out, err
		}
		execution.ScopeDigest = sha256.Sum256(raw)
		// Scope coverage precedes executor admission. Keep the precise Task scope
		// even when no Conductor exists, then fail only the fresh claimed Run.
		out.Nodes[node.ID] = AgentBinding{ExecutorKey: node.ExecutorKey, AdmissionError: admissionErr,
			Crew:      crew.ResolveRequest{Project: current.Project, Revision: current.Revision, ConfigDigest: current.Digest, Agent: agent.ID, Tools: []crew.ToolID{}},
			Execution: execution, ContextView: "conflict-analysis",
			Budget:          studio.BudgetSnapshot{Source: material.BudgetReference, Allocation: &budgetplan.Policy{Reference: material.BudgetReference}},
			BudgetConductor: &crew.ResolveRequest{Project: current.Project, Revision: current.Revision, ConfigDigest: current.Digest},
			Progress:        studio.ProgressPolicy{Revision: "project-progress", WindowSteps: 10},
			Output:          flow.Port{Name: "repair_proposal", Type: "repair_proposal", Version: 1}, Outcome: "analyzed"}
	}
	return out, nil
}
