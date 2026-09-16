package bridge

import (
	"context"

	"github.com/almightie0214/igor-theora/internal/flow"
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
	if err = a.reconcilePendingToolOperations(ctx, command.Claim.Project); err != nil {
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
