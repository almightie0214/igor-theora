package bridge

import (
	"context"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func planSessionTask(project flow.ProjectKey, c DevelopmentTaskConfig) (DevelopmentTaskConfig, error) {
	stages := make(map[flow.DevelopmentStage]AgentBinding, len(c.Stages))
	for stage, binding := range c.Stages {
		d := *binding.Development
		paths, err := studio.PlanTaskPaths(d.WorktreeRoot, binding.Execution.Scratch, string(project), string(c.Goal), string(c.Task), c.Workflow)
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
	if b.Development != nil && q.ContextKey != "" {
		scope.OperationKeys = append(scope.OperationKeys, checkpointOperationKey(b.Development.GitRepository, q.WorkflowRun, q.ContextKey))
	}
	if err = s.rt.agents.store.PrepareWaitingWorkContinuation(ctx, q); err != nil {
		return scope, false, err
	}
	p, err := s.rt.agents.store.PlanWorkWorkspace(ctx, workWorkspaceCommand(q, b))
	if err != nil {
		return scope, false, err
	}
	if b.Development != nil && b.Development.Stage == flow.DevelopmentFix {
		// Fix still prepares its stage containers before resolving its distinct
		// correction/conflict provenance; that binding boundary belongs to #308.
		scope.WritePaths = append(scope.WritePaths, p.WritePaths...)
	} else {
		scope.WritePaths = p.WritePaths
	}
	return scope, p.Session != nil, nil
}

func workWorkspaceCommand(q studio.WorkExecutionRequest, b AgentBinding) studio.WorkWorkspaceCommand {
	c := studio.WorkWorkspaceCommand{Request: q, Execution: b.Execution}
	if b.Development != nil {
		c.GitRepository, c.WorktreeRoot = b.Development.GitRepository, b.Development.WorktreeRoot
	}
	return c
}

func (a *agentRuntime) validateWorkWorkspace(ctx context.Context, q flow.ExecutionRequest, p studio.WorkWorkspacePlan) error {
	return a.store.ValidateWorkWorkspace(ctx, p, func(ctx context.Context, paths []string) error {
		resources := flow.ExecutionResources{WritePaths: paths}
		if p.Workspace != nil {
			resources.OperationKeys = []string{p.Workspace.GitRepository}
		}
		return a.root.flow.ValidateExecutionResources(ctx, q, resources)
	})
}

func (s *developmentSession) allocateTaskPaths(ctx context.Context, q flow.ExecutionRequest, b AgentBinding) error {
	paths := studio.TaskPaths{Worktrees: b.Development.WorktreeRoot, Scratch: b.Execution.Scratch}
	return studio.AllocateTaskPaths(ctx, paths, func(ctx context.Context, path string) error {
		return s.rt.root.flow.ValidateExecutionResources(ctx, q, flow.ExecutionResources{WritePaths: []string{path}})
	})
}
