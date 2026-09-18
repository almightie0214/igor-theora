package bridge

import (
	"context"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// DispatchReady is trusted composition, not a Studio scheduler. Bindings are
// selected by the claimed Node, never by concurrent arrival order. Every Node
// must have an explicit physical workspace scope in command.Claim.Resources.
// Provider slots are still reserved separately by ExecuteCodex's route port.
// Callers must not mutate command or bindings until the batch has drained.
func (a *agentRuntime) DispatchReady(ctx context.Context, command flow.DispatchCommand, bindings map[flow.NodeID]AgentBinding) (*flow.DispatchBatch, error) {
	ctx, done, err := a.begin(ctx)
	if err != nil {
		return nil, err
	}
	if err = a.reconcileExecutionOperations(ctx, command.Claim.Project, func(_ context.Context, source flow.ExecutionOperationSource) (AgentBinding, error) {
		return bindings[source.Request.Node], nil
	}); err != nil {
		done()
		return nil, err
	}
	if err = a.reconcileParallelPublications(ctx, command.Claim, bindings); err != nil {
		done()
		return nil, err
	}
	batch, err := a.root.flow.DispatchReady(ctx, command, func(ctx context.Context, q flow.ExecutionRequest) (flow.SettleReceipt, error) {
		return withAgentClaimLease(ctx, q, flowClaimLeaseDuration/3, a.root.flow.RenewLease, func(execution context.Context, settlement *claimSettlement) (flow.SettleReceipt, error) {
			binding := bindings[q.Node]
			if binding.Development != nil {
				return a.executeDevelopment(execution, q, binding, settlement)
			}
			wanted := flow.ExecutionResources{WritePaths: []string{binding.Execution.Workspace}}
			if binding.Execution.Scratch != "" {
				wanted.WritePaths = append(wanted.WritePaths, binding.Execution.Scratch)
			}
			if err := a.root.flow.ValidateExecutionResources(execution, q, wanted); err != nil {
				return a.settleAdmissionFailure(execution, q, err, settlement)
			}
			return a.executeClaim(execution, q, binding, settlement)
		})
	})
	// Even partial admission errors retain runtime ownership until all claim
	// executors finish. Stop cancels this parent and drains before store shutdown.
	go func() {
		batch.Wait()
		done()
	}()
	return batch, err
}

// Bind each publication target to its configured Task, not an arbitrary sibling
// in the dispatch map. Conflicting bindings cannot select a target by map order.
func (a *agentRuntime) reconcileParallelPublications(ctx context.Context, c flow.ClaimCommand, bindings map[flow.NodeID]AgentBinding) error {
	development := false
	for _, binding := range bindings {
		development = development || binding.Development != nil
	}
	if !development {
		return nil
	}
	bundle, err := a.root.flow.QueryBundle(ctx, c.Project, c.Goal, 0)
	if err != nil {
		return err
	}
	targets := map[flow.TaskID]studio.IntegrationGitTarget{}
	for _, task := range bundle.Tasks {
		for _, node := range task.Graph.Nodes {
			binding := bindings[node.ID]
			if binding.Development == nil || binding.ExecutorKey != node.ExecutorKey {
				continue
			}
			target := binding.Development.IntegrationGitTarget
			if previous, found := targets[task.ID]; found && previous != target {
				return studio.ErrConflict
			}
			targets[task.ID] = target
		}
	}
	return a.reconcilePublications(ctx, c.Project, func(goal flow.GoalID, task flow.TaskID) (studio.IntegrationGitTarget, bool) {
		target, found := targets[task]
		return target, found && goal == bundle.ID
	})
}
