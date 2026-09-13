package studio

import "time"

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
