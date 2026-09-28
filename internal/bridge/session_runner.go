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
			return s.rt.agents.reconcilePublications(ctx, project, s.integrationTarget)
		},
		Prepare: func(ctx context.Context, work flow.WorkRequirement) (flow.ExecutionResources, error) {
			_, resources, err := s.prepareSessionCandidate(ctx, work)
			return resources, err
		},
		Execute: func(ctx context.Context, q flow.ExecutionRequest) (flow.SettleCommand, error) {
			work, err := s.rt.root.flow.QueryWorkRequirement(ctx, q)
			if err != nil {
				return flow.SettleCommand{}, err
			}
			node, _, err := s.prepareSessionCandidate(ctx, work)
			if err != nil {
				return flow.SettleCommand{}, err
			}
			_, err = s.executeClaim(ctx, q, node)
			return flow.SettleCommand{}, err
		},
	}
}
