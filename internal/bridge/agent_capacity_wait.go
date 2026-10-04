package bridge

import (
	"context"
	"github.com/almightie0214/igor-theora/internal/budgetplan"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// The Studio executor retains one execution across capacity waits. Every wake
// repeats Flow's current-authority guard before admitting a provider request.
func (a *agentRuntime) executeCodex(ctx context.Context, q flow.ExecutionRequest, c studio.LoopCommand) (studio.LoopResult, error) {
	if err := a.bindInvestigationBriefing(ctx, q, &c); err != nil {
		return studio.LoopResult{}, err
	}
	c.AllocationPort = &studio.TokenAllocationPort{
		Read: func(ctx context.Context, account string, p budgetplan.Policy) (budgetplan.Allocation, error) {
			return a.root.flow.TokenAllocation(ctx, q, account, p)
		},
		Grant: func(ctx context.Context, r budgetplan.Request, assessment budgetplan.Assessment, guard func(func() error) error) (budgetplan.Grant, error) {
			return a.root.flow.AllocateTokens(ctx, q, r, assessment, guard)
		},
	}
	c.Claim = &studio.CallExecutionClaim{Project: string(q.Project), RunID: q.RunID}
	c.OnWaiting = func(ctx context.Context, _ studio.LoopResult) error {
		receipt, err := a.store.LoopCheckpoint(ctx, c.Lane, c.Run)
		if err != nil {
			return err
		}
		return a.root.flow.RecordExecutionCheckpoint(ctx, q, receipt)
	}
	return a.executor.ExecuteCodex(ctx, c, a.codex)
}
