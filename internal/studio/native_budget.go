package studio

import (
	"context"
	"encoding/json"
	"fmt"
)

// A terminal local stop permits budget handoff only when no earlier effect or
// required meter/settlement remains unresolved. It never edits uncertainty lists.
func nativeBudgetSettled(b BudgetSummary) bool {
	return len(b.Unsettled) == 0 && len(b.UnsettledEffects) == 0 && len(b.SettlementUnsettled) == 0 && !b.cappedMeterUnknown()
}

// Check the durable counters before dispatch: a settled limit is a resumable
// terminal, not a transport failure. Unknown dispatch/effect evidence stays fenced.
func (s *Store) nativeBudgetStop(ctx context.Context, c LoopCommand, r *LoopResult) (bool, error) {
	var raw []byte
	if err := s.db.QueryRowContext(ctx, `SELECT summary FROM studio_budget_accounts WHERE head=?`, c.Run).Scan(&raw); err != nil {
		return false, err
	}
	var budget BudgetSummary
	if err := json.Unmarshal(raw, &budget); err != nil {
		return false, err
	}
	budget.WallMilliseconds = max(budget.WallMilliseconds, newLoopBudget(budget).elapsed())
	if !nativeBudgetSettled(budget) {
		return false, ErrConflict
	}
	if err := s.nativeEffectFence(ctx, c.Lane, c.Run, InvocationResult{}); err != nil {
		return false, err
	}
	var pending int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM studio_http_intents i LEFT JOIN studio_http_responses r ON r.dispatch=i.dispatch AND r.kind='response' WHERE i.run_id=? AND r.dispatch IS NULL AND NOT EXISTS(SELECT 1 FROM studio_http_responses confirmation WHERE confirmation.dispatch=i.dispatch AND confirmation.kind='confirmation' AND json_extract(confirmation.evidence,'$.Effect') IN ('ended','not_dispatched'))`, c.Run).Scan(&pending); err != nil {
		return false, err
	}
	if pending != 0 {
		return false, ErrConflict
	}
	reason := ""
	if reached(budget.Limits.WallMilliseconds, budget.WallMilliseconds) {
		reason = "time_limit"
	} else if reached(budget.Limits.MaxSteps, budget.Steps) {
		reason = "step_limit"
	}
	if reason == "" {
		return false, nil
	}
	r.Outcome = "budget_exhausted"
	budget.Reason = reason
	r.Budget = &budget
	return true, nil
}

func (b BudgetSummary) cappedMeterUnknown() bool {
	return (b.Limits.CostMicros != nil && b.CostMicros == nil) || (b.Limits.ReasoningTokens != nil && b.ReasoningTokens == nil)
}

// Step admission constrains another provider invocation, not consumption of an
// already charged response. All effect/usage/settlement fences still run first.
func (s *Store) nativeTurnAdmission(ctx context.Context, c LoopCommand, r *LoopResult) (bool, error) {
	candidate := *r
	stopped, err := s.nativeBudgetStop(ctx, c, &candidate)
	if err != nil || !stopped {
		return stopped, err
	}
	if c.CodexComposition {
		next := fmt.Sprintf("%s-inv-%d", c.Run, r.InvocationOrdinal+1)
		var responses int
		err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM studio_http_responses r JOIN studio_http_intents i ON i.dispatch=r.dispatch AND r.kind='response' JOIN studio_selections s ON s.id=i.selection WHERE i.run_id=? AND s.invocation=?`, c.Run, next).Scan(&responses)
		if err != nil {
			return false, err
		}
		if responses == 1 {
			return false, nil
		}
	}
	*r = candidate
	return true, nil
}
