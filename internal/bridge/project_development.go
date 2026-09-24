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
	GitRepository          string
	RoleContractRepository string
	WorktreeRoot           string
	ScratchRoot            string
	IntegrationGitTarget   studio.IntegrationGitTarget
	GoExecutable           string
}

func validateProjectDevelopment(c *ProjectDevelopmentConfig) error {
	for _, path := range []string{c.GitRepository, c.WorktreeRoot, c.ScratchRoot, c.IntegrationGitTarget.GitRepository} {
		if !filepath.IsAbs(path) {
			return errors.New("project execution requires absolute directories")
		}
	}
	for _, path := range []string{c.GitRepository, c.IntegrationGitTarget.GitRepository} {
		if err := validateProjectDirectory(path); err != nil {
			return err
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
	if err = studio.ValidateIntegrationSource(context.Background(), c.GitRepository, target); err != nil {
		return err
	}
	roots := []string{c.WorktreeRoot, c.ScratchRoot}
	for _, path := range roots {
		if err := validateProjectDirectoryAncestor(path); err != nil {
			return err
		}
	}
	for _, path := range roots {
		if err := os.MkdirAll(path, 0700); err != nil {
			return err
		}
		if err := validateProjectDirectory(path); err != nil {
			return err
		}
	}
	return nil
}

func validateProjectDirectoryAncestor(path string) error {
	ancestor := filepath.Clean(path)
	for {
		info, err := os.Lstat(ancestor)
		if err == nil {
			physical, physicalErr := filepath.EvalSymlinks(ancestor)
			if !info.IsDir() || physicalErr != nil || physical != ancestor {
				return errors.New("project execution requires existing physical directories")
			}
			return nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return errors.New("project execution requires existing physical directories")
		}
		next := filepath.Dir(ancestor)
		if next == ancestor {
			return errors.New("project execution requires existing physical directories")
		}
		ancestor = next
	}
}

func validateProjectDirectory(path string) error {
	physical, err := filepath.EvalSymlinks(path)
	if err != nil || physical != filepath.Clean(path) {
		return errors.New("project execution requires existing physical directories")
	}
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() {
		return errors.New("project execution directory unavailable")
	}
	return nil
}

func projectStageBinding(project crew.ProjectKey, p *ProjectDevelopmentConfig, stage flow.DevelopmentStage) AgentBinding {
	coding := stage == flow.DevelopmentImplement || stage == flow.DevelopmentFix
	binding := AgentBinding{ExecutorKey: "development." + string(stage), ProcessTools: coding,
		AutoCrew: coding || stage == flow.DevelopmentReview, Crew: crew.ResolveRequest{Project: project},
		Execution: studio.ExecutionScope{Scratch: p.ScratchRoot}, ContextView: "project-task", Budget: studio.BudgetSnapshot{Source: "project-execution"},
		Progress:    studio.ProgressPolicy{Revision: "project-progress", WindowSteps: 10},
		Development: &DevelopmentBinding{Stage: stage, GitRepository: p.GitRepository, WorktreeRoot: p.WorktreeRoot, IntegrationGitTarget: p.IntegrationGitTarget}}
	if coding || stage == flow.DevelopmentReview {
		binding.Budget.Allocation = &budgetplan.Policy{Reference: "project-execution:" + string(project)}
		binding.BudgetConductor = &crew.ResolveRequest{Project: project}
	}
	return binding
}
