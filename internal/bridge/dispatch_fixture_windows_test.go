//go:build theora_fixture && windows

package bridge

import (
	"context"
	"errors"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// dispatchNextFixture exercises lower-level owner boundaries without restoring
// the retired foreground production entrypoint.
func (a *agentRuntime) dispatchNextFixture(ctx context.Context, claim flow.ClaimCommand, binding AgentBinding) (flow.SettleReceipt, error) {
	ctx, done, err := a.begin(ctx)
	if err != nil {
		return flow.SettleReceipt{}, err
	}
	defer done()
	if err = a.reconcileExecutionOperations(ctx, claim.Project, func(_ context.Context, source flow.ExecutionOperationSource) (AgentBinding, error) {
		if binding.ExecutorKey != source.Request.ExecutorKey {
			return AgentBinding{}, nil
		}
		return binding, nil
	}); err != nil {
		return flow.SettleReceipt{}, err
	}
	if binding.Development != nil {
		if err = a.reconcilePublications(ctx, claim.Project, func(flow.GoalID, flow.TaskID) (studio.IntegrationGitTarget, bool) {
			return binding.Development.IntegrationGitTarget, true
		}); err != nil {
			return flow.SettleReceipt{}, err
		}
	}
	receipt, err := a.root.flow.Claim(ctx, claim)
	if err != nil {
		return flow.SettleReceipt{}, err
	}
	if receipt.Replayed || receipt.Request == nil {
		return flow.SettleReceipt{}, studio.ErrConflict
	}
	q := *receipt.Request
	command, executeErr := a.withDispatch(ctx, q, func(execution context.Context) (flow.SettleCommand, error) {
		return a.executeCommand(execution, q, binding)
	})
	if command.RunID == "" {
		return flow.SettleReceipt{}, executeErr
	}
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if command.Reason == "cancelled" {
		accepted, _, settleErr := a.root.flow.SettleTaskCancellation(persist, command, "account unavailable")
		return accepted, errors.Join(executeErr, settleErr)
	}
	if _, err = a.root.flow.ObserveExecution(persist, command); err != nil {
		return flow.SettleReceipt{}, errors.Join(executeErr, err)
	}
	accepted, err := a.root.flow.AcceptExecution(persist, command)
	return accepted, errors.Join(executeErr, err)
}
