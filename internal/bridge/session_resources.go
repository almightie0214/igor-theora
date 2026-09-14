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

func (s *developmentSession) plannedSessionResources(ctx context.Context, bundle flow.GoalBundle, node flow.Node, b AgentBinding) (flow.ExecutionResources, error) {
	scope := sessionResources(b)
	if b.Development == nil {
		return scope, nil
	}
	plan, err := s.rt.root.flow.PlanWorkSession(ctx, bundle.Project, bundle.ID, node.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return scope, nil
	}
	if err != nil {
		return scope, err
	}
	q, err := studioClaimRequest(plan.Request, plan.Material)
	if err != nil {
		return scope, err
	}
	m, err := s.rt.agents.store.WorkSession(ctx, q)
	if errors.Is(err, sql.ErrNoRows) {
		return scope, nil
	}
	if err != nil {
		return scope, err
	}
	scope.WritePaths = append(scope.WritePaths, m.Admission.Execution.Scratch)
	if m.Admission.Review != nil {
		return scope, nil
	}
	w, err := s.rt.agents.store.WorkSessionWorkspace(ctx, m)
	if err != nil || w.GitRepository != b.Development.GitRepository {
		return scope, errors.Join(studio.ErrConflict, err)
	}
	// Commit receipts live beside source; reserving only source misses those
	// writes. The allocator-owned slot is the smallest complete retained domain.
	scope.WritePaths = append(scope.WritePaths, filepath.Dir(w.Path))
	return scope, nil
}

func (s *developmentSession) allocateTaskPaths(ctx context.Context, q flow.ExecutionRequest, b AgentBinding) error {
	paths := studio.TaskPaths{Worktrees: b.Development.WorktreeRoot, Scratch: b.Execution.Scratch}
	return studio.AllocateTaskPaths(ctx, paths, func(ctx context.Context, path string) error {
		return s.rt.root.flow.ValidateExecutionResources(ctx, q, flow.ExecutionResources{WritePaths: []string{path}})
	})
}
