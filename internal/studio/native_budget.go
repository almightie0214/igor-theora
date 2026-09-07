package studio

import (
	"context"
	"encoding/json"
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
	if len(budget.Unsettled) != 0 || len(budget.UnsettledEffects) != 0 || len(budget.SettlementUnsettled) != 0 {
		return false, ErrConflict
	}
	if err := s.nativeEffectFence(ctx, c.Lane, c.Run, InvocationResult{}); err != nil {
		return false, err
	}
	var pending int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM studio_http_intents i LEFT JOIN studio_http_responses r ON r.dispatch=i.dispatch WHERE i.run_id=? AND r.dispatch IS NULL`, c.Run).Scan(&pending); err != nil {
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
