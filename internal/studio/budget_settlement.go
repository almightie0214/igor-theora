package studio

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Receipt/checkpoint settlement survives the execution deadline. File operations
// already in progress drain synchronously; timeout never asserts they had no effect.
func (e *AgentExecutor) finishBudget(ctx context.Context, c LoopCommand, r *LoopResult, b *loopBudget) error {
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	settlementErr := e.settleBudgetEffects(persist, c, b)
	if settlementErr != nil {
		b.summary.SettlementUnsettled = append(b.summary.SettlementUnsettled, "tool-settlement")
	}
	if r.Progress.Step == 0 {
		r.Progress = ProgressCheckpoint{ContextView: r.ContextView, Signal: "admitted_no_dispatch", Action: "suspend"}
		if err := e.store.saveProgress(persist, c.Lane, c.Run, r.Progress); err != nil {
			b.summary.SettlementUnsettled = append(b.summary.SettlementUnsettled, "checkpoint")
			settlementErr = errors.Join(settlementErr, err)
		}
	}
	remainingWork := b.summary.RemainingWork
	b.decideFinal(r, b.elapsed())
	// A failed observation write keeps the durable active claim fenced. Do not
	// publish a terminal receipt that implies checkpoint settlement succeeded.
	if settlementErr != nil {
		return settlementErr
	}
	if err := e.store.saveLoop(persist, r); err != nil {
		b.summary.RemainingWork = remainingWork
		r.OutputDigest = [32]byte{}
		b.summary.SettlementUnsettled = append(b.summary.SettlementUnsettled, "loop-storage")
		b.decideFinal(r, b.summary.WallMilliseconds)
		return err
	}
	return nil
}

func (e *AgentExecutor) settleBudgetEffects(ctx context.Context, c LoopCommand, b *loopBudget) error {
	if len(b.summary.UnsettledEffects) == 0 {
		return nil
	}
	// No matching receipt is also unresolved: admission/settlement may have failed.
	for cursor := ""; ; {
		effects, err := e.store.ToolEffects(ctx, c.Lane, c.Run, cursor, 100)
		if err != nil {
			return err
		}
		for _, effect := range effects {
			if effect.Call == b.summary.UnsettledEffects[0] && effect.Status != ToolEffectUnknown {
				b.summary.UnsettledEffects = nil
				return nil
			}
		}
		if len(effects) < 100 {
			return nil
		}
		cursor = effects[len(effects)-1].Dispatch
	}
}

func (e *AgentExecutor) applyBudgetTool(ctx context.Context, c LoopCommand, invocation string, tool *LoopTool, r *LoopResult, p *progressTracker, b *loopBudget) (ChatMessage, error) {
	if err := ctx.Err(); err != nil {
		return ChatMessage{}, err
	}
	b.summary.UnsettledEffects = []string{invocation + "-tool"}
	if err := e.store.recordBudget(ctx, c.Run, b.summary); err != nil {
		return ChatMessage{}, err
	}
	message, err := e.applyLoopTool(ctx, c, invocation, tool, r, p)
	if err == nil {
		b.summary.UnsettledEffects = nil
	}
	return message, err
}

func (e *AgentExecutor) finalBudgetCheckpoint(ctx context.Context, c LoopCommand, p *progressTracker, r *LoopResult, input *ChatInput) error {
	if r.Progress.Invocations >= uint64(len(r.Dispatches)) {
		return nil
	}
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	invocation := fmt.Sprintf("%s-inv-%d", c.Run, len(r.Dispatches))
	return e.checkpointLoop(persist, c, invocation, p, r, input)
}
