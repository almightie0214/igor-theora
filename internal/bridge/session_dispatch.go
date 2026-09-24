package bridge

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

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
	config.ExecutionCapacity = c.Capacity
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
	for _, route := range c.CallRoutes {
		if err := rt.root.flow.ConfigureCallRoute(ctx, route.Route, route.Limits); err != nil {
			return err
		}
	}
	return nil
}

type sessionNodeKey struct {
	goal flow.GoalID
	node flow.NodeID
}

type sessionMaterial struct {
	resources  map[flow.GoalID]map[flow.NodeID]flow.ExecutionResources
	bindings   map[sessionNodeKey]sessionNode
	expected   map[flow.GoalID]map[flow.NodeID][32]byte
	retryAfter time.Duration
}

func (s *developmentSession) dispatch(ctx context.Context, capacity int) (*flow.DispatchBatch, time.Duration, error) {
	if err := s.rt.agents.reconcileExecutionOperations(ctx, s.config.API.Project, s.operationBinding); err != nil {
		return nil, 0, err
	}
	if err := s.rt.agents.reconcilePublications(ctx, s.config.API.Project, s.integrationTarget); err != nil {
		return nil, 0, err
	}
	if capacity <= 0 {
		return nil, time.Second, nil
	}
	material, err := s.material(ctx)
	if err != nil {
		return nil, 0, err
	}
	material.retryAfter, err = s.recoveryRetryAfter(ctx, material.retryAfter)
	if err != nil {
		return nil, 0, err
	}
	command := flow.ProjectClaimCommand{Project: s.config.API.Project, CommandID: sessionCommand(), ReplayClass: flow.ReplayUnknown, Resources: material.resources, ExpectedWork: material.expected}
	batch, err := s.rt.root.flow.DispatchProjectReady(ctx, command, capacity, func(ctx context.Context, q flow.ExecutionRequest) (flow.SettleReceipt, error) {
		return withAgentClaimLease(ctx, q, flowClaimLeaseDuration/3, s.rt.root.flow.RenewLease, func(ctx context.Context, settlement *claimSettlement) (flow.SettleReceipt, error) {
			node, ok := material.bindings[sessionNodeKey{q.Goal, q.Node}]
			if !ok {
				return s.rt.agents.settleAdmissionFailure(ctx, q, errors.New("unconfigured executor"), settlement)
			}
			if q.Node == node.task.InputNode {
				return s.executeSessionInput(ctx, q, node.task, settlement)
			}
			if node.binding.ExecutorKey == node.task.TriageExecutor && node.task.TriageExecutor != "" {
				return s.executeSessionTriage(ctx, q, node.task, settlement)
			}
			binding, err := s.bindClaim(ctx, q, node)
			if err != nil {
				if ctx.Err() != nil && node.binding.Development != nil && node.binding.Development.Stage == flow.DevelopmentGate {
					return s.parkSessionInput(ctx, q, settlement, "gate_approval")
				}
				if node.binding.Development != nil && node.binding.AdmissionError != nil && err == node.binding.AdmissionError {
					return s.rt.agents.settleCrewConfigurationFailure(ctx, q, node.binding, err, settlement)
				}
				return s.rt.agents.settleAdmissionFailure(ctx, q, err, settlement)
			}
			return s.rt.agents.executeClaim(ctx, q, binding, settlement)
		})
	})
	return batch, material.retryAfter, err
}

func (s *developmentSession) recoveryRetryAfter(ctx context.Context, delay time.Duration) (time.Duration, error) {
	operations, err := s.rt.root.flow.PendingExecutionOperations(ctx, s.config.API.Project)
	if err != nil {
		return delay, err
	}
	publications, err := s.rt.root.flow.PendingIntegrationIntents(ctx, s.config.API.Project)
	if err != nil {
		return delay, err
	}
	if len(operations)+len(publications) != 0 && (delay == 0 || delay > time.Second) {
		return time.Second, nil
	}
	return delay, nil
}

// Prepare only Flow's dependency-ready candidates. The digest is checked in the
// claim transaction; occupied resources remain an ordinary Flow wait.
func (s *developmentSession) material(ctx context.Context) (sessionMaterial, error) {
	out := sessionMaterial{resources: map[flow.GoalID]map[flow.NodeID]flow.ExecutionResources{}, bindings: map[sessionNodeKey]sessionNode{}, expected: map[flow.GoalID]map[flow.NodeID][32]byte{}}
	work, err := s.rt.root.flow.QueryAdmissionWork(ctx, s.config.API.Project)
	if err != nil {
		return out, err
	}
	if len(work) > 0 {
		if err := s.ensureProjectCallRoutes(ctx); err != nil {
			return out, err
		}
	}
	for _, candidate := range work {
		node, resources, err := s.prepareSessionCandidate(ctx, candidate)
		if err != nil {
			return out, err
		}
		goal, id := candidate.Request.Goal, candidate.Request.Node
		if out.resources[goal] == nil {
			out.resources[goal] = map[flow.NodeID]flow.ExecutionResources{}
			out.expected[goal] = map[flow.NodeID][32]byte{}
		}
		out.resources[goal][id] = resources
		out.bindings[sessionNodeKey{goal, id}] = node
		out.expected[goal][id] = candidate.Digest
		if delay := candidate.Observation.RetryAfter; delay > 0 && (out.retryAfter == 0 || delay < out.retryAfter) {
			out.retryAfter = delay
		}
	}
	return out, nil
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

func configuredSessionBinding(c DevelopmentTaskConfig, graph flow.ExecutionGraph, node flow.Node) (AgentBinding, bool) {
	if graph.Development != nil {
		for _, stage := range graph.Development.Nodes {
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
	b, ok := c.Nodes[node.ID]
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
	if q.ResumeExisting {
		resumed, err := s.bindWaitingRun(ctx, q, b)
		if !errors.Is(err, sql.ErrNoRows) {
			return resumed, err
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
