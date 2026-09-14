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
	project := crew.ProjectKey(bundle.Project)
	out := DevelopmentTaskConfig{Goal: bundle.ID, Task: task.ID, Stages: map[flow.DevelopmentStage]AgentBinding{}, GoExecutable: p.GoExecutable,
		InputNode: flow.NodeID(string(task.ID) + "-input"), InputExecutor: "development.input", Specification: task.Description, TriageExecutor: "development.triage"}
	for _, stage := range []flow.DevelopmentStage{flow.DevelopmentImplement, flow.DevelopmentPrepare, flow.DevelopmentGate, flow.DevelopmentReview, flow.DevelopmentFix, flow.DevelopmentPublish} {
		coding := stage == flow.DevelopmentImplement || stage == flow.DevelopmentFix
		out.Stages[stage] = AgentBinding{ExecutorKey: "development." + string(stage), ProcessTools: coding && p.ProcessTools,
			AutoCrew: coding || stage == flow.DevelopmentReview, Crew: crew.ResolveRequest{Project: project},
			Execution: studio.ExecutionScope{Scratch: p.ScratchRoot}, ContextView: "project-task", Budget: studio.BudgetSnapshot{Source: "project-execution"},
			Progress:    studio.ProgressPolicy{Revision: "project-progress", WindowSteps: 10},
			Development: &DevelopmentBinding{Stage: stage, GitRepository: p.GitRepository, WorktreeRoot: p.WorktreeRoot, IntegrationGitTarget: p.IntegrationGitTarget}}
		if coding || stage == flow.DevelopmentReview {
			b := out.Stages[stage]
			b.Budget.Allocation = &budgetplan.Policy{Reference: "project-execution:" + string(project)}
			b.BudgetConductor = &crew.ResolveRequest{Project: project}
			out.Stages[stage] = b
		}
	}
	out, err := projectAnalysisBindings(project, p, task, out)
	return out, true, err
}
