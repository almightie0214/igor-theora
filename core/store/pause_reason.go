package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/almightie0214/igor-theora/core/graph"
)

// Recheck intent under the same writer lock as the lifecycle update.
func checkPauseSelection(ctx context.Context, tx *sql.Tx, task graph.Task, tr graph.Transition) error {
	if tr.PauseReason != graph.AnswerWait && !(task.PauseReason == graph.AnswerWait && tr.To == graph.Running) {
		return nil
	}
	var selected bool
	if err := tx.QueryRowContext(ctx, `SELECT execution_selected FROM tasks WHERE goal_id=? AND id=?`, task.GoalID, task.ID).Scan(&selected); err != nil {
		return fmt.Errorf("read pause selection: %w", err)
	}
	if !selected {
		return fmt.Errorf("answer wait requires execution selection: %w", graph.ErrTransitionNotAllowed)
	}
	return nil
}
