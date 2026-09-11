package bridge

import (
	"context"
	"errors"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
	"time"
)

// Bridge keeps the existing Flow claim lease while Studio is nonterminal.
// Availability wakes rerun owner validation, never manufacture a settlement.
func (a *agentRuntime) executeCodex(ctx context.Context, q flow.ExecutionRequest, c studio.LoopCommand) (studio.LoopResult, error) {
	c.Claim = &studio.CallExecutionClaim{Project: string(q.Project), RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}
	var waiting *studio.LoopResult
	for {
		changed := a.store.AvailabilityChanges()
		if err := a.root.flow.RegisterCallWait(ctx, q, string(c.Run)); err != nil {
			if waiting != nil {
				return *waiting, errors.Join(studio.ErrRunWaiting, err)
			}
			return studio.LoopResult{}, err
		}
		if err := a.root.flow.ContinueCallWait(ctx, q); err != nil {
			if waiting != nil {
				return *waiting, errors.Join(studio.ErrRunWaiting, err)
			}
			return studio.LoopResult{}, err
		}
		r, err := a.executor.ExecuteCodex(ctx, c, a.codex)
		if !errors.Is(err, studio.ErrRunWaiting) {
			if waiting != nil && ctx.Err() != nil {
				return *waiting, errors.Join(studio.ErrRunWaiting, err, ctx.Err())
			}
			return r, err
		}
		waiting = &r
		persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		registerErr := a.root.flow.RegisterCallWait(persist, q, string(c.Run))
		cancel()
		if registerErr != nil {
			return r, registerErr
		}
		if err := a.store.WaitForCapacity(ctx, c.Run, changed); err != nil {
			return r, errors.Join(studio.ErrRunWaiting, err)
		}
	}
}
