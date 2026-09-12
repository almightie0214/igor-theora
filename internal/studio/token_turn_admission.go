package studio

import (
	"context"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

func (e *AgentExecutor) admitWorkerTurn(ctx context.Context, c LoopCommand, input *InvocationRequest, r *LoopResult) (bool, error) {
	if stopped, err := e.store.nativeTurnAdmission(ctx, c, r); stopped || err != nil {
		return stopped, err
	}
	if err := e.validateLoopExecution(ctx, c); err != nil {
		return false, err
	}
	// Recovery first consumes the already charged response and settles its Tools.
	// Supervision gates new worker calls, never receipt replay.
	if c.CodexComposition {
		var responses int
		next := fmt.Sprintf("%s-inv-%d", c.Run, r.InvocationOrdinal+1)
		err := e.store.db.QueryRowContext(ctx, `SELECT count(*) FROM studio_http_responses r JOIN studio_http_intents i ON i.dispatch=r.dispatch JOIN studio_selections s ON s.id=i.selection WHERE i.run_id=? AND s.invocation=? AND r.kind='response'`, c.Run, next).Scan(&responses)
		if err != nil {
			return false, err
		}
		if responses != 0 {
			return false, nil
		}
	}
	return e.currentTokenAssessment(ctx, c, input, r)
}

func (e *AgentExecutor) currentTokenAssessment(ctx context.Context, c LoopCommand, input *InvocationRequest, r *LoopResult) (bool, error) {
	for {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		stopped, err := e.superviseTokens(ctx, c, input, r)
		if !errors.Is(err, budgetplan.ErrStale) {
			return stopped, err
		}
		// A changed observation needs a new frozen evaluation, not a refill from
		// stale advice. User cancellation and live Flow authority still gate it.
		if err := e.validateLoopExecution(ctx, c); err != nil {
			return false, err
		}
	}
}

func (e *AgentExecutor) checkSubmittedTokens(ctx context.Context, c LoopCommand, input *InvocationRequest, r *LoopResult) error {
	_, err := e.currentTokenAssessment(ctx, c, input, r)
	if err == nil {
		r.Outcome = "completed"
	} else {
		r.Outcome = "interrupted"
	}
	return err
}
