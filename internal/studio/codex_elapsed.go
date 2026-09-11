package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

// Complete live-run wall accounting includes preparation and local Tools. The
// caller's monotonic baseline is the cumulative total at fence acquisition;
// max avoids charging HTTP time twice. All durable meters/unknowns are retained.
func (s *Store) recordCodexElapsed(ctx context.Context, run AgentRunID, elapsed uint64) error {
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	return s.loopTransaction(persist, func(tx *sql.Tx) error {
		if err := checkContextLoopFence(persist, tx, run); err != nil {
			return err
		}
		var raw []byte
		if err := tx.QueryRowContext(persist, `SELECT summary FROM studio_budget_accounts WHERE head=?`, run).Scan(&raw); err != nil {
			return err
		}
		var summary BudgetSummary
		if err := json.Unmarshal(raw, &summary); err != nil {
			return err
		}
		summary.WallMilliseconds = max(summary.WallMilliseconds, elapsed)
		return saveBudget(persist, tx, run, &summary)
	})
}
