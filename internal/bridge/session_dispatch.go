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

func (s *developmentSession) dispatch(ctx context.Context, capacity int) (*flow.DispatchBatch, time.Duration, error) {
	if capacity <= 0 {
		return nil, 0, nil
	}
	resources, bindings, delay, err := s.material(ctx)
	if err != nil {
		return nil, 0, err
	}
	command := flow.ProjectClaimCommand{Project: s.config.API.Project, CommandID: sessionCommand(), ReplayClass: flow.ReplayUnknown, Resources: resources}
	batch, err := s.rt.root.flow.DispatchProjectReady(ctx, command, capacity, func(ctx context.Context, q flow.ExecutionRequest) (flow.SettleReceipt, error) {
		return withAgentClaimLease(ctx, q, flowClaimLeaseDuration/3, s.rt.root.flow.RenewLease, func(ctx context.Context, settlement *claimSettlement) (flow.SettleReceipt, error) {
			node, ok := bindings[sessionNodeKey{q.Goal, q.Node}]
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
				return s.rt.agents.settleAdmissionFailure(ctx, q, err, settlement)
			}
			return s.rt.agents.executeClaim(ctx, q, binding, settlement)
		})
	})
	return batch, delay, err
}

// Refresh immutable graph/stage and Crew revisions before each admission. A
// newly expanded node is bound only through its trusted Task/stage executor.
func (s *developmentSession) material(ctx context.Context) (map[flow.GoalID]map[flow.NodeID]flow.ExecutionResources, map[sessionNodeKey]sessionNode, time.Duration, error) {
	resources := map[flow.GoalID]map[flow.NodeID]flow.ExecutionResources{}
	bindings := map[sessionNodeKey]sessionNode{}
	progress, err := s.rt.root.flow.QueryExecutionScopeProgress(ctx, s.config.API.Project)
	if err != nil {
		return nil, nil, 0, err
	}
	if len(progress.Goals) > 0 {
		if err := s.ensureProjectCallRoutes(ctx); err != nil {
			return nil, nil, 0, err
		}
	}
	var delay time.Duration
	for _, goal := range progress.Goals {
		q, err := s.rt.root.flow.QueryRuntime(ctx, s.config.API.Project, goal.Goal)
		if err != nil {
			return nil, nil, 0, err
		}
		resources[goal.Goal] = map[flow.NodeID]flow.ExecutionResources{}
		if err = s.bindBundle(ctx, q.Snapshot.Bundle, resources[goal.Goal], bindings); err != nil {
			return nil, nil, 0, err
		}
		if q.RetryAfter > 0 && (delay == 0 || q.RetryAfter < delay) {
			delay = q.RetryAfter
		}
	}
	return resources, bindings, delay, nil
}

func (s *developmentSession) bindBundle(ctx context.Context, bundle flow.GoalBundle, resources map[flow.NodeID]flow.ExecutionResources, bindings map[sessionNodeKey]sessionNode) error {
	for _, task := range bundle.Tasks {
		config, ok, err := s.bundleTaskConfig(ctx, bundle, task)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		for _, node := range task.Graph.Nodes {
			if node.ReviewTriage != nil && config.TriageExecutor != "" && node.ExecutorKey == config.TriageExecutor {
				resources[node.ID] = flow.ExecutionResources{}
				bindings[sessionNodeKey{bundle.ID, node.ID}] = sessionNode{binding: AgentBinding{ExecutorKey: node.ExecutorKey}, task: config}
				continue
			}
			if node.ID == config.InputNode && node.ExecutorKey == config.InputExecutor {
				resources[node.ID] = flow.ExecutionResources{}
				bindings[sessionNodeKey{bundle.ID, node.ID}] = sessionNode{task: config}
				continue
			}
			binding, ok := configuredSessionBinding(config, task.Graph, node)
			if !ok {
				continue
			}
			// Host bindings describe fresh work. Pin current Crew only after the
			// claimed Run's retained admission and continuation have been checked.
			binding.Crew.Revision, binding.Crew.ConfigDigest = 0, crew.Digest{}
			resources[node.ID], err = s.plannedSessionResources(ctx, bundle, node, binding)
			if err != nil {
				return err
			}
			bindings[sessionNodeKey{bundle.ID, node.ID}] = sessionNode{binding, config}
		}
	}
	return nil
}

func (s *developmentSession) bundleTaskConfig(ctx context.Context, bundle flow.GoalBundle, task flow.Task) (DevelopmentTaskConfig, bool, error) {
	for _, c := range s.config.Tasks {
		if c.Goal == bundle.ID && c.Task == task.ID {
			planned, err := planSessionTask(bundle.Project, c)
			return planned, true, err
		}
	}
	c, found, err := s.projectTask(ctx, bundle, task)
	if err != nil || !found {
		return c, found, err
	}
	c, err = planSessionTask(bundle.Project, c)
	return c, found, err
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
		b.BindProcess = func(ctx context.Context, w studio.WorktreeReceipt, scope studio.ExecutionScope, req crew.ResolveRequest) (studio.ExecutionScope, *studio.ProcessToolAuthority, error) {
			next, authority, err := s.bindProcess(ctx, q, w, scope, req)
			if err == nil && authority != nil {
				authority.WithEffect = func(ctx context.Context, id string, execute func() (bool, error)) error {
					return s.rt.agents.withDevelopmentEffect(ctx, q, w.GitRepository, "process-"+id, execute)
				}
			}
			return next, authority, err

		}
	}
	if q.ResumeExisting {
		resumed, err := s.bindWaitingRun(ctx, q, b)
		if !errors.Is(err, sql.ErrNoRows) {
			return resumed, err
		}
	}
	if b.Development == nil {
		return b, s.rt.root.flow.ValidateExecutionResources(ctx, q, sessionResources(b))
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
