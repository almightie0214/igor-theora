package studio

import (
	"context"
	"encoding/json"
)

// A terminal local stop permits budget handoff only when no earlier effect or
// required meter/settlement remains unresolved. It never edits uncertainty lists.
func runBudgetSettled(b BudgetSummary) bool {
	return len(b.Unsettled) == 0 && len(b.UnsettledEffects) == 0 && len(b.SettlementUnsettled) == 0 && !b.cappedMeterUnknown()
}

// Admission and context recovery require all earlier effects and meters to be
// settled. Elapsed time never grants or revokes execution authority.
func (s *Store) invocationExecutionReady(ctx context.Context, c LoopCommand) error {
	var raw []byte
	if err := s.db.QueryRowContext(ctx, `SELECT summary FROM studio_budget_accounts WHERE head=?`, c.Run).Scan(&raw); err != nil {
		return err
	}
	var budget BudgetSummary
	if err := json.Unmarshal(raw, &budget); err != nil {
		return err
	}
	if !runBudgetSettled(budget) {
		return ErrConflict
	}
	if err := s.invocationEffectFence(ctx, c.Lane, c.Run, InvocationResult{}); err != nil {
		return err
	}
	var pending int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM studio_http_intents i LEFT JOIN studio_http_responses r ON r.dispatch=i.dispatch AND r.kind='response' WHERE i.run_id=? AND r.dispatch IS NULL AND NOT EXISTS(SELECT 1 FROM studio_http_responses confirmation WHERE confirmation.dispatch=i.dispatch AND confirmation.kind='confirmation' AND json_extract(confirmation.evidence,'$.Effect') IN ('ended','not_dispatched'))`, c.Run).Scan(&pending); err != nil {
		return err
	}
	if pending != 0 {
		return ErrConflict
	}
	return nil
}

func (b BudgetSummary) cappedMeterUnknown() bool {
	return (b.Limits.CostMicros != nil && b.CostMicros == nil) || (b.Limits.ReasoningTokens != nil && b.ReasoningTokens == nil)
}
