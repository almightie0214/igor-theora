package bridge

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// ProjectDevelopmentConfig is trusted host configuration shared by newly
// authored Tasks. It contains no Goal IDs, role prompts or model selections.
type ProjectDevelopmentConfig struct {
	GitRepository        string
	WorktreeRoot         string
	ScratchRoot          string
	IntegrationGitTarget studio.IntegrationGitTarget
	GoExecutable         string
	ProcessTools         bool
}

func validateProjectDevelopment(c *ProjectDevelopmentConfig) error {
	for _, path := range []string{c.GitRepository, c.WorktreeRoot, c.ScratchRoot, c.IntegrationGitTarget.GitRepository} {
		if !filepath.IsAbs(path) {
			return errors.New("project execution requires absolute directories")
		}
		physical, err := filepath.EvalSymlinks(path)
		if err != nil || physical != filepath.Clean(path) {
			return errors.New("project execution requires existing physical directories")
		}
		info, err := os.Stat(path)
		if err != nil || !info.IsDir() {
			return errors.New("project execution directory unavailable")
		}
	}
	if !filepath.IsAbs(c.GoExecutable) {
		return errors.New("project execution requires an absolute Go executable")
	}
	target, err := studio.PinIntegrationGitTarget(context.Background(), c.IntegrationGitTarget.RepositoryRefKey, c.IntegrationGitTarget.GitRepository, c.IntegrationGitTarget.BranchRef)
	if err != nil {
		return err
	}
	if target != c.IntegrationGitTarget {
		return errors.New("project integration target pin changed")
	}
	return nil
}

func (s *developmentSession) projectTask(ctx context.Context, bundle flow.GoalBundle, task flow.Task) (DevelopmentTaskConfig, bool, error) {
	p := s.config.API.Development
	if p == nil || task.Graph.Development == nil || task.Graph.Development.IntegrationGitTargetKey != p.IntegrationGitTarget.RepositoryRefKey {
		return DevelopmentTaskConfig{}, false, nil
	}
	current, err := s.rt.root.crew.QueryCurrent(ctx, crew.ProjectKey(bundle.Project))
	if err != nil {
		return DevelopmentTaskConfig{}, false, err
	}
	out := DevelopmentTaskConfig{Goal: bundle.ID, Task: task.ID, Stages: map[flow.DevelopmentStage]AgentBinding{}, GoExecutable: p.GoExecutable,
		InputNode: flow.NodeID(string(task.ID) + "-input"), InputExecutor: "development.input", Specification: task.Description, TriageExecutor: "development.triage"}
	for _, stage := range []flow.DevelopmentStage{flow.DevelopmentImplement, flow.DevelopmentPrepare, flow.DevelopmentGate, flow.DevelopmentReview, flow.DevelopmentFix, flow.DevelopmentPublish} {
		role := crew.RoleImplementer
		if stage == flow.DevelopmentReview {
			role = crew.RoleReviewer
		} else if stage == flow.DevelopmentFix {
			role = crew.RoleFixer
		}
		agent, tools, err := projectRole(current, role, p.ProcessTools)
		if err != nil {
			return out, false, err
		}
		coding := stage == flow.DevelopmentImplement || stage == flow.DevelopmentFix
		out.Stages[stage] = AgentBinding{ExecutorKey: "development." + string(stage), ProcessTools: coding && p.ProcessTools,
			Crew:      crew.ResolveRequest{Project: current.Project, Agent: agent, Tools: tools},
			Execution: studio.ExecutionScope{Scratch: p.ScratchRoot}, ContextView: "project-task", Budget: studio.BudgetSnapshot{Source: "project-execution"},
			Progress:    studio.ProgressPolicy{Revision: "project-progress", WindowSteps: 10},
			Development: &DevelopmentBinding{Stage: stage, GitRepository: p.GitRepository, WorktreeRoot: p.WorktreeRoot, IntegrationGitTarget: p.IntegrationGitTarget}}
		if coding || stage == flow.DevelopmentReview {
			b := out.Stages[stage]
			b.Budget.Allocation = &budgetplan.Policy{Reference: "project-execution:" + string(current.Project)}
			b.BudgetConductor = &crew.ResolveRequest{Project: current.Project, Revision: current.Revision, ConfigDigest: current.Digest}
			out.Stages[stage] = b
		}
	}
	out, err = projectAnalysisBindings(current, p, task, out)
	return out, true, err
}

func projectRole(current crew.ConfigRevision, role crew.RoleID, process bool) (crew.AgentID, []crew.ToolID, error) {
	agent, err := crew.SelectRoleAgent(current.Registry, role)
	if err != nil {
		return "", nil, err
	}
	p := agent.Tools
	effective, err := crew.ResolveEffectiveTools(role, p.ToolCatalog, p.Authority, p.Scopes)
	if err != nil {
		return "", nil, err
	}
	var tools []crew.ToolID
	for _, tool := range effective.Tools() {
		switch tool {
		case "workspace.read", "source.read", "workspace.write", "workspace.patch":
			tools = append(tools, tool)
		case "process.run":
			if process {
				tools = append(tools, tool)
			}
		}
	}
	return agent.ID, tools, nil
}
