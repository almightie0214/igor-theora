package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

var ErrRunWaiting = errors.New("execution awaits capacity or effect reconciliation")

func (s *Store) waitBudgetCheckpoint(ctx context.Context, run AgentRunID, r *LoopResult, live bool) error {
	return s.loopTransaction(ctx, func(tx *sql.Tx) error {
		if err := checkContextLoopFence(ctx, tx, run); err != nil {
			return err
		}
		var raw []byte
		if err := tx.QueryRowContext(ctx, `SELECT summary FROM studio_budget_accounts WHERE head=?`, run).Scan(&raw); err != nil {
			return err
		}
		var b BudgetSummary
		if err := json.Unmarshal(raw, &b); err != nil {
			return err
		}
		baseline := b
		if live && r.Budget != nil {
			baseline = *r.Budget
		}
		b.WallMilliseconds = max(b.WallMilliseconds, newLoopBudget(baseline).elapsed())
		b.StartedAt = time.Now().UTC()
		if err := saveBudget(ctx, tx, run, &b); err != nil {
			return err
		}
		r.Budget = &b
		return nil
	})
}
