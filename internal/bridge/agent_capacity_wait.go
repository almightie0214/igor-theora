package bridge

import (
	"context"
	"errors"
	"github.com/almightie0214/igor-theora/internal/budgetplan"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// Bridge keeps the existing Flow claim lease while Studio is nonterminal.
// Availability wakes rerun owner validation, never manufacture a settlement.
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
	c.Claim = &studio.CallExecutionClaim{Project: string(q.Project), RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}
	var waiting *studio.LoopResult
	for {
		changed := a.store.AvailabilityChanges()
		r, err := a.executor.ExecuteCodex(ctx, c, a.codex)
		if !errors.Is(err, studio.ErrRunWaiting) {
			if waiting != nil && ctx.Err() != nil {
				return *waiting, errors.Join(studio.ErrRunWaiting, err, ctx.Err())
			}
			return r, err
		}
		waiting = &r
		receipt, checkpointErr := a.store.LoopCheckpoint(ctx, c.Lane, c.Run)
		if checkpointErr != nil {
			return r, errors.Join(studio.ErrRunWaiting, checkpointErr)
		}
		if err := a.root.flow.RecordExecutionCheckpoint(ctx, q, receipt); err != nil {
			return r, errors.Join(studio.ErrRunWaiting, err)
		}
		if err := a.store.WaitForCapacity(ctx, c.Run, changed); err != nil {
			return r, errors.Join(studio.ErrRunWaiting, err)
		}
	}
}
