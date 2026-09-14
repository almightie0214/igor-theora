package bridge

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func planSessionTask(project flow.ProjectKey, c DevelopmentTaskConfig) (DevelopmentTaskConfig, error) {
	stages := make(map[flow.DevelopmentStage]AgentBinding, len(c.Stages))
	for stage, binding := range c.Stages {
		d := *binding.Development
		paths, err := studio.PlanTaskPaths(d.WorktreeRoot, binding.Execution.Scratch, string(project), string(c.Goal), string(c.Task))
		if err != nil {
			return c, err
		}
		d.WorktreeRoot, binding.Execution.Scratch = paths.Worktrees, paths.Scratch
		binding.Development = &d
		stages[stage] = binding
	}
	c.Stages = stages
	return c, nil
}

func (s *developmentSession) plannedSessionResources(ctx context.Context, work flow.WorkRequirement, b AgentBinding) (flow.ExecutionResources, bool, error) {
	scope := sessionResources(b)
	q, err := studioClaimRequest(work.Request, work.Material)
	if err != nil {
		return scope, false, err
	}
	m, err := s.rt.agents.store.WorkSession(ctx, q)
	if errors.Is(err, sql.ErrNoRows) {
		return scope, false, nil
	}
	if err != nil {
		return scope, false, err
	}
	scope.WritePaths = append(scope.WritePaths, m.Admission.Execution.Scratch)
	if b.Development == nil {
		if m.Admission.Execution.Workspace != m.Admission.Execution.Scratch {
			scope.WritePaths = append(scope.WritePaths, m.Admission.Execution.Workspace)
		}
		return scope, true, nil
	}
	if m.Admission.Review != nil {
		return scope, true, nil
	}
	w, err := s.rt.agents.store.WorkSessionWorkspace(ctx, m)
	if err != nil || w.GitRepository != b.Development.GitRepository {
		return scope, false, errors.Join(studio.ErrConflict, err)
	}
	// Commit receipts live beside source; reserving only source misses those
	// writes. The allocator-owned slot is the smallest complete retained domain.
	scope.WritePaths = append(scope.WritePaths, filepath.Dir(w.Path))
	return scope, true, nil
}

func (s *developmentSession) allocateTaskPaths(ctx context.Context, q flow.ExecutionRequest, b AgentBinding) error {
	paths := studio.TaskPaths{Worktrees: b.Development.WorktreeRoot, Scratch: b.Execution.Scratch}
	return studio.AllocateTaskPaths(ctx, paths, func(ctx context.Context, path string) error {
		return s.rt.root.flow.ValidateExecutionResources(ctx, q, flow.ExecutionResources{WritePaths: []string{path}})
	})
}
