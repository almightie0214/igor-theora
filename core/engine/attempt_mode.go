package engine

import (
	"context"
	"github.com/almightie0214/igor-theora/core/graph"
)

func (e *Engine) failureChoice(ctx context.Context, a *attemptState, source int64, out outcome) outcome {
	if out.err != nil {
		return out
	}
	if ctx.Err() != nil {
		out.event.Failure, out.event.LimitReached = graph.Interrupted, false
		return out
	}
	if !graph.ConsumesAttempt(out.event.Failure, out.event.LimitReached) {
		return out
	}
	active, err := e.deps.Store.AttemptChoicesActive(ctx)
	if err != nil {
		return outcome{choice: true, err: err}
	}
	if !active {
		return out
	}
	_, eligible, err := e.attemptAdviceSource(ctx, a.task, source)
	if err != nil {
		return outcome{choice: true, err: err}
	}
	if !eligible {
		return out
	}
	a.choiceSource = source
	state, err := e.deps.Store.TaskExecution(ctx, ref(a.task))
	if err != nil {
		return outcome{choice: true, err: err}
	}
	a.choiceGeneration = state.Generation
	return e.returnAttempt(ctx, a)
}
