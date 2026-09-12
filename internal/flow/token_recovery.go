package flow

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

// Only Flow converts its recorded supervisory recovery into the existing
// retry policy. Effects and replay safety are still checked by decideFailure;
// exhaustion follows the normal exception path instead of an incident per check.
func tokenRecoveryProjection(ctx context.Context, tx *sql.Tx, c SettleCommand) (SettleCommand, error) {
	if c.TokenAssessment == "" {
		return c, nil
	}
	if c.Class != "budget_exhausted" || len(c.Checkpoint) == 0 {
		return c, ErrInvalidResult
	}
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT receipt FROM flow_token_allocations WHERE project=? AND event=? AND run_id=?`, c.Project, c.TokenAssessment, c.RunID).Scan(&raw)
	if err != nil {
		return c, err
	}
	var grant budgetplan.Grant
	if err := json.Unmarshal(raw, &grant); err != nil {
		return c, err
	}
	if grant.Assessment.State == "recovery_required" {
		c.Class, c.Reason = "retryable_failure", "token_supervision_recovery_required"
		c.workContinuation = true
	}
	return c, nil
}
