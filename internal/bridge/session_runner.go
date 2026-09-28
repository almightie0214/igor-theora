package bridge

import (
	"context"
	"errors"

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
		Results: s.restoreExecutionResults,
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

func (s *developmentSession) restoreExecutionResults(ctx context.Context, project flow.ProjectKey) ([]flow.SettleCommand, error) {
	requests, err := s.rt.root.flow.PendingExecutionRequests(ctx, project)
	if err != nil {
		return nil, err
	}
	commands := make([]flow.SettleCommand, 0, len(requests))
	for _, q := range requests {
		if s.rt.agents.dispatchActive(q) {
			continue
		}
		work, queryErr := s.rt.root.flow.QueryWorkRequirement(ctx, q)
		if queryErr != nil {
			return nil, queryErr
		}
		node, _, prepareErr := s.prepareSessionCandidate(ctx, work)
		if prepareErr != nil {
			return nil, prepareErr
		}
		command, executeErr := s.executeCommand(ctx, q, node)
		if command.RunID != "" {
			commands = append(commands, command)
			continue
		}
		if executeErr != nil && !errors.Is(executeErr, context.Canceled) {
			return commands, executeErr
		}
	}
	return commands, nil
}
