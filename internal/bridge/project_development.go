package bridge

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// ProjectDevelopmentConfig is trusted host configuration shared by newly
// authored Tasks. It contains no Goal IDs, role prompts or model selections.
type ProjectDevelopmentConfig struct {
	Repository   string
	WorktreeRoot string
	ScratchRoot  string
	Target       studio.IntegrationGitTarget
	GoExecutable string
	ProcessTools bool
}

func validateProjectDevelopment(c *ProjectDevelopmentConfig) error {
	for _, path := range []string{c.Repository, c.WorktreeRoot, c.ScratchRoot, c.Target.Repository} {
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
	target, err := studio.PinIntegrationGitTarget(context.Background(), c.Target.Key, c.Target.Repository, c.Target.Ref)
	if err != nil {
		return err
	}
	if target != c.Target {
		return errors.New("project integration target pin changed")
	}
	return nil
}

func (s *developmentSession) projectTask(ctx context.Context, bundle flow.GoalBundle, task flow.Task) (DevelopmentTaskConfig, bool, error) {
	p := s.config.API.Development
	if p == nil || task.Graph.Development == nil || task.Graph.Development.IntegrationTarget != p.Target.Key {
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
		profile, tools, err := projectRole(current, role, p.ProcessTools)
		if err != nil {
			return out, false, err
		}
		coding := stage == flow.DevelopmentImplement || stage == flow.DevelopmentFix
		out.Stages[stage] = AgentBinding{ExecutorKey: "development." + string(stage), ProcessTools: coding && p.ProcessTools,
			Crew:      crew.ResolveRequest{Project: current.Project, Profile: profile, Tools: tools},
			Execution: studio.ExecutionScope{Scratch: p.ScratchRoot}, ContextView: "project-task", Budget: studio.BudgetSnapshot{Source: "project-execution"},
			Progress:    studio.ProgressPolicy{Revision: "project-progress", WindowSteps: 10},
			Development: &DevelopmentBinding{Stage: stage, Repository: p.Repository, WorktreeRoot: p.WorktreeRoot, Target: p.Target}}
	}
	return out, true, nil
}

func projectRole(current crew.ConfigRevision, role crew.RoleID, process bool) (crew.ProfileID, []crew.ToolID, error) {
	var profile crew.ProfileID
	for _, p := range current.Registry.Profiles {
		if p.Role != role {
			continue
		}
		if profile != "" {
			return "", nil, errors.New("project execution requires one profile per developer role")
		}
		profile = p.ID
	}
	if profile == "" {
		return "", nil, errors.New("project developer role is not configured")
	}
	var tools []crew.ToolID
	for _, material := range current.Materials {
		if material.Profile != profile {
			continue
		}
		effective, err := crew.ResolveEffectiveTools(role, material.ToolCatalog, material.Authority, material.Scopes)
		if err != nil {
			return "", nil, err
		}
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
	}
	return profile, tools, nil
}
