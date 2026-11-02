package engine

import (
	"context"

	"github.com/almightie0214/igor-theora/core/graph"
)

// failureChoice hands one exhausted failure to the mechanical choice rule.
func (e *Engine) failureChoice(ctx context.Context, a *attemptState, source int64, out outcome) outcome {
	if out.err != nil {
		return out
	}
	if ctx.Err() != nil {
		out.event.Failure = graph.Interrupted
		return out
	}
	if !graph.ConsumesAttempt(out.event.Failure) {
		return out
	}
	a.choiceSource = source
	return e.returnAttempt(ctx, a)
}
