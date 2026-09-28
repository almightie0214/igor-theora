package bridge

import (
	"context"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
)

// executionRunnerPorts are wired once at startup. Flow owns every per-Run
// selection and progression decision; Bridge only adapts owner boundaries.
func (s *developmentSession) executionRunnerPorts() flow.ExecutionRunnerPorts {
	return flow.ExecutionRunnerPorts{
		Registry: func(ctx context.Context, project flow.ProjectKey) (flow.WorkAgentRegistry, error) {
			registry, err := s.rt.root.crew.QueryCurrentWorkRegistry(ctx, crew.ProjectKey(project))
			return flowWorkAgentRegistry(registry), err
		},
		Reconcile: func(ctx context.Context, project flow.ProjectKey) error {
			if err := s.rt.agents.reconcileExecutionOperations(ctx, project, s.operationBinding); err != nil {
				return err
			}
			if err := s.rt.agents.reconcilePublications(ctx, project, s.integrationTarget); err != nil {
				return err
			}
			return s.rt.agents.reconcileKnowledge(ctx, project)
		},
		Prepare: func(ctx context.Context, work flow.WorkRequirement) (flow.ExecutionResources, error) {
			_, resources, err := s.prepareSessionCandidate(ctx, work)
			return resources, err
		},
		Retained: s.restoreExecutionRequests,
		Execute: func(ctx context.Context, q flow.ExecutionRequest) (flow.SettleCommand, error) {
			work, err := s.rt.root.flow.QueryWorkRequirement(ctx, q)
			if err != nil {
				return flow.SettleCommand{}, err
			}
			node, _, err := s.prepareSessionCandidate(ctx, work)
			if err != nil {
				return flow.SettleCommand{}, err
			}
			return s.executeCommand(ctx, q, node)
		},
		Recovery: func(ctx context.Context, command flow.TaskCompletionRecoveryCommand) (flow.TaskCompletionOwnerEvidence, error) {
			evidence, _, err := s.taskCompletionOwnerEvidence(ctx, command)
			return evidence, err
		},
	}
}

func (s *developmentSession) restoreExecutionRequests(ctx context.Context, project flow.ProjectKey) ([]flow.ExecutionRequest, error) {
	requests, err := s.rt.root.flow.PendingExecutionRequests(ctx, project)
	if err != nil {
		return nil, err
	}
	retained := make([]flow.ExecutionRequest, 0, len(requests))
	for _, q := range requests {
		if s.rt.agents.dispatchActive(q) {
			continue
		}
		retained = append(retained, q)
	}
	return retained, nil
}
