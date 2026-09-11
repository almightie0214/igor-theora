package studio

import (
	"context"
	"database/sql"
	"encoding/json"
)

// The dispatch owner may revalidate after inserting its own unsent intent. Only
// that intent is excluded; older unknown effects and meters remain blocking.
func (s *Store) failureUsageSettled(ctx context.Context, c SelectionCommand) bool {
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		var raw []byte
		if err := tx.QueryRowContext(ctx, `SELECT summary FROM studio_budget_accounts WHERE head=?`, c.Run).Scan(&raw); err != nil {
			return err
		}
		var budget BudgetSummary
		if err := json.Unmarshal(raw, &budget); err != nil {
			return err
		}
		if !nativeBudgetSettled(budget) || reached(budget.Limits.WallMilliseconds, newLoopBudget(budget).elapsed()) || reached(budget.Limits.MaxSteps, budget.Steps) {
			return ErrConflict
		}
		var pending int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM studio_http_intents i LEFT JOIN studio_http_responses r ON r.dispatch=i.dispatch AND r.kind='response' WHERE i.run_id=? AND r.dispatch IS NULL AND NOT EXISTS(SELECT 1 FROM studio_http_responses confirmation WHERE confirmation.dispatch=i.dispatch AND confirmation.kind='confirmation' AND json_extract(confirmation.evidence,'$.Effect') IN ('ended','not_dispatched')) AND i.dispatch<>?`, c.Run, c.Dispatch).Scan(&pending); err != nil {
			return err
		}
		if pending != 0 {
			return ErrConflict
		}
		return nil
	})
	return err == nil
}
