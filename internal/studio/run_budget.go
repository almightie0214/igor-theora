package studio

import (
	"context"
	"encoding/json"
)

// Budget handoff requires settled provider HTTP effects and required meters.
// UnsettledEffects records provider dispatch uncertainty, not native writer
// liveness; the current execution authority owns that separate boundary.
// This check never edits either uncertainty list.
func runBudgetSettled(b BudgetSummary) bool {
	return len(b.Unsettled) == 0 && len(b.UnsettledEffects) == 0 && !b.cappedMeterUnknown()
}

// Admission and context recovery require earlier provider HTTP effects and
// meters to be settled. Elapsed time never grants or revokes execution authority.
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
	var pending int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM studio_http_intents i LEFT JOIN studio_http_responses r ON r.dispatch=i.dispatch AND r.kind='response' WHERE json_extract(i.owner,'$.Studio.AgentRun')=? AND `+unresolvedCallIntentPredicate, c.Run).Scan(&pending); err != nil {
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
