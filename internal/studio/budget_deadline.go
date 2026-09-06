package studio

import (
	"context"
	"encoding/json"
	"time"
)

// Effect executors intersect their caller context with the durable active Run
// deadline. A bounded manifest alone cannot mint a fresh process/file timeout.
func (s *Store) budgetEffectContext(ctx context.Context, m RunManifest) (context.Context, context.CancelFunc, error) {
	if m.Admission.Budget.WallMilliseconds == nil {
		return ctx, func() {}, nil
	}
	var raw []byte
	err := s.db.QueryRowContext(ctx, `SELECT summary FROM studio_budget_accounts WHERE head=? AND EXISTS (SELECT 1 FROM studio_loops WHERE run_id=? AND result IS NULL)`, m.ID, m.ID).Scan(&raw)
	if err != nil {
		return ctx, func() {}, err
	}
	var summary BudgetSummary
	if err = json.Unmarshal(raw, &summary); err != nil {
		return ctx, func() {}, err
	}
	b := loopBudget{summary: summary, started: summary.StartedAt}
	bounded, cancel := b.executionContext(ctx)
	return bounded, cancel, nil
}

func newLoopBudget(summary BudgetSummary) *loopBudget {
	if summary.Steps == 0 {
		zeroReasoning, zeroCost := uint64(0), uint64(0)
		summary.ReasoningTokens, summary.CostMicros = &zeroReasoning, &zeroCost
	}
	// Reattach a monotonic clock for live execution after reading durable time.
	age := time.Since(summary.StartedAt)
	if age < 0 {
		age = 0
	}
	return &loopBudget{summary: summary, started: time.Now().Add(-age)}
}
