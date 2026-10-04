package bridge

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func StartDevelopmentSession(ctx context.Context, config Config, c DevelopmentSessionConfig) (*LocalAPIServer, string, error) {
	bypass, port := c.API.LocalAuthBypass, c.API.ListenPort
	raw, err := json.Marshal(c)
	if err != nil {
		return nil, "", err
	}
	if err = json.Unmarshal(raw, &c); err != nil {
		return nil, "", err
	}
	c.API.LocalAuthBypass, c.API.ListenPort = bypass, port
	if err := validateSessionConfig(c); err != nil {
		return nil, "", err
	}
	return startLocalAPI(ctx, config, c.API, &c)
}

type sessionNode struct {
	binding AgentBinding
	task    DevelopmentTaskConfig
}

func configureDevelopmentRuntime(ctx context.Context, rt *bridgeRuntime, c DevelopmentSessionConfig) error {
	if c.API.Development != nil {
		if err := ensureProjectCrew(ctx, rt.root.crew, crew.ProjectKey(c.API.Project), c.API.Development.RoleContractRepository); err != nil {
			return err
		}
	}
	return nil
}

func (s *developmentSession) executeCommand(ctx context.Context, q flow.ExecutionRequest, node sessionNode) (flow.SettleCommand, error) {
	return s.rt.agents.withDispatch(ctx, q, func(ctx context.Context) (flow.SettleCommand, error) {
		return s.executeDispatchedCommand(ctx, q, node)
	})
}

func (s *developmentSession) executeDispatchedCommand(ctx context.Context, q flow.ExecutionRequest, node sessionNode) (flow.SettleCommand, error) {
	if node.binding.ExecutorKey == "" && q.WorkUnit != node.task.InputNode {
		return s.rt.agents.admissionFailureCommand(q, errors.New("unconfigured executor"))
	}
	if q.WorkUnit == node.task.InputNode {
		return s.executeSessionInput(ctx, q, node.task)
	}
	if node.binding.ExecutorKey == node.task.TriageExecutor && node.task.TriageExecutor != "" {
		return s.executeSessionTriage(ctx, q, node.task)
	}
	binding, err := s.bindClaim(ctx, q, node)
	if err != nil {
		if ctx.Err() != nil && node.binding.Development != nil && node.binding.Development.Stage == flow.DevelopmentGate {
			return s.parkSessionInput(q, "gate_approval")
		}
		if node.binding.Development != nil && node.binding.AdmissionError != nil && err == node.binding.AdmissionError {
			return s.rt.agents.crewConfigurationFailureCommand(ctx, q, node.binding, err)
		}
		return s.rt.agents.admissionFailureCommand(q, err)
	}
	return s.rt.agents.executeCommand(ctx, q, binding)
}

// Reconciliation retains the configured target even when the Task no longer
// appears in the current graph. The API still checks the original intent/queue.
func (s *developmentSession) integrationTarget(goal flow.GoalID, task flow.TaskID) (studio.IntegrationGitTarget, bool) {
	if s.config.API.Development != nil {
		return s.config.API.Development.IntegrationGitTarget, true
	}
	for _, c := range s.config.Tasks {
		if c.Goal == goal && c.Task == task {
			binding, ok := c.Stages[flow.DevelopmentPublish]
			if ok && binding.Development != nil {
				return binding.Development.IntegrationGitTarget, true
			}
		}
	}
	return studio.IntegrationGitTarget{}, false
}

// Retained implementation objects live in the development source repository,
// which can differ from the publication target repository/ref. Deterministic
// assignment producers must authenticate the former, never infer it from target.
func (s *developmentSession) developmentRepository(goal flow.GoalID, task flow.TaskID) (string, bool) {
	if s.config.API.Development != nil {
		repository := s.config.API.Development.GitRepository
		return repository, repository != ""
	}
	for _, c := range s.config.Tasks {
		if c.Goal != goal || c.Task != task {
			continue
		}
		for _, b := range c.Stages {
			if b.Development != nil && b.Development.GitRepository != "" {
				return b.Development.GitRepository, true
			}
		}
	}
	return "", false
}

func configuredSessionBinding(c DevelopmentTaskConfig, graph flow.WorkflowSpecification, node flow.WorkUnit) (AgentBinding, bool) {
	if graph.Development != nil {
		for _, stage := range graph.Development.Units {
			if stage.ID != node.ID || stage.Retired {
				continue
			}
			b, ok := c.Stages[stage.Stage]
			if !ok || b.ExecutorKey != node.ExecutorKey {
				return AgentBinding{}, false
			}
			d := *b.Development
			b.Development = &d
			return b, true
		}
	}
	b, ok := c.Units[node.ID]
	return b, ok && b.Development == nil && b.ExecutorKey == node.ExecutorKey
}

func sessionResources(b AgentBinding) flow.ExecutionResources {
	r := flow.ExecutionResources{WritePaths: []string{b.Execution.Scratch}}
	if b.Development == nil {
		if b.Execution.Workspace != b.Execution.Scratch {
			r.WritePaths = append(r.WritePaths, b.Execution.Workspace)
		}
		return r
	}
	d := b.Development
	r.WritePaths = append(r.WritePaths, d.WorktreeRoot)
	r.OperationKeys = []string{d.GitRepository}
	if d.Stage == flow.DevelopmentPublish {
		r.EffectKeys = append(r.EffectKeys, d.IntegrationGitTarget.RepositoryRefKey)
	}
	return r
}

func (s *developmentSession) bindClaim(ctx context.Context, q flow.ExecutionRequest, node sessionNode) (AgentBinding, error) {
	b := node.binding
	if b.ProcessTools {
		b.BindProcess = func(ctx context.Context, w studio.WorktreeReceipt, scope studio.ExecutionScope, req crew.ResolveRequest) (studio.ExecutionScope, *studio.ToolEffectAuthority, error) {
			return s.bindProcess(ctx, q, w, scope, req)
		}
	}
	if b.Development == nil {
		work, err := s.rt.root.flow.QueryWorkRequirement(ctx, q)
		if err != nil {
			return b, err
		}
		request, err := studioClaimRequest(q, work.Material)
		if err != nil {
			return b, err
		}
		plan, err := s.rt.agents.store.PlanWorkWorkspace(ctx, workWorkspaceCommand(request, b))
		if err != nil {
			return b, err
		}
		return b, s.rt.agents.validateWorkWorkspace(ctx, q, plan)
	}
	if q.ContinuationRun != "" || len(q.ReplacedRuns) != 0 {
		continued, found, err := s.bindContinuation(ctx, q, b)
		if err != nil || found {
			return continued, err
		}
	}
	return s.bindFreshDevelopment(ctx, q, node, b)
}

// Fresh selection and allocation follow all retained-work restoration checks.
func (s *developmentSession) bindFreshDevelopment(ctx context.Context, q flow.ExecutionRequest, node sessionNode, b AgentBinding) (AgentBinding, error) {
	if b.AdmissionError != nil {
		return b, b.AdmissionError
	}
	if b.Development.Stage == flow.DevelopmentFinalize {
		// The finalizer consumes the source's exact protected workspace. It
		// neither allocates nor needs authority over the parent worktree root.
		return b, nil
	}
	if b.Development.Stage == flow.DevelopmentImplement || b.Development.Stage == flow.DevelopmentReview {
		var err error
		b, err = s.rt.agents.prepareWorkCrew(ctx, q, b)
		if err != nil {
			return b, err
		}
		if err = s.allocateTaskPaths(ctx, q, b); err != nil {
			return b, err
		}
		return s.claimScratch(ctx, q, b)
	}
	if err := s.allocateTaskPaths(ctx, q, b); err != nil {
		return b, err
	}
	switch b.Development.Stage {
	case flow.DevelopmentGate:
		return s.bindGate(ctx, q, node)
	case flow.DevelopmentFix:
		return s.bindFix(ctx, q, b)
	}
	return b, nil
}
