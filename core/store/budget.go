package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

// Recorded on the stopped implement, not the run that decided it.
func (s *Store) GrantBudget(ctx context.Context, ref graph.TaskRef, reason, by string) (err error) {
	if strings.TrimSpace(reason) == "" {
		return errors.New("budget grant reason must not be empty")
	}
	if err := checkBy(by); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin budget grant: %w", err)
	}
	defer rollback(tx, &err)
	task, err := scanTask(tx.QueryRowContext(ctx, "SELECT "+taskColumns+" FROM tasks WHERE goal_id=? AND id=?", ref.GoalID, ref.ID))
	if err != nil {
		return err
	}
	if err := grantBudget(ctx, tx, task, reason, by); err != nil {
		return err
	}
	return tx.Commit()
}

func grantBudget(ctx context.Context, tx *sql.Tx, task graph.Task, reason, by string) error {
	if strings.TrimSpace(reason) == "" {
		return errors.New("budget grant reason must not be empty")
	}
	ref := graph.TaskRef{GoalID: task.GoalID, ID: task.ID}
	tr, err := graph.Next(task, graph.Event{Kind: graph.BudgetGrant})
	if err != nil {
		return err
	}
	if strings.HasPrefix(task.BlockedReason, "line_budget: ") {
		return grantLines(ctx, tx, task, tr, reason, by)
	}
	var runID int64
	err = tx.QueryRowContext(ctx, `SELECT id FROM runs WHERE goal_id=? AND task_id=? AND stage='implement' AND status='failed' AND failure='budget_exhausted' ORDER BY id DESC LIMIT 1`, ref.GoalID, ref.ID).Scan(&runID)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("budget blocked task has no matching implement run")
	}
	if err != nil {
		return fmt.Errorf("read budget grant run: %w", err)
	}
	now := time.Now()
	if err := appendNote(ctx, tx, runID, map[string]any{"budget_grant": map[string]string{"by": by, "reason": reason}}, now); err != nil {
		return err
	}
	return applyTransition(ctx, tx, task, tr, now)
}
