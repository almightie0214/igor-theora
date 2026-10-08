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

// TellOnce makes retries of a Telegram request idempotent across all Task runs.
// The three-Task cap belongs to the request, not the short-lived agent run.
func (s *Store) TellOnce(ctx context.Context, ref graph.TaskRef, text, by, key string) (added bool, err error) {
	if strings.TrimSpace(text) == "" {
		return false, ErrTellEmpty
	}
	if err := checkBy(by); err != nil {
		return false, err
	}
	if !strings.HasPrefix(key, "briefing:") || len(key) == len("briefing:") {
		return false, errors.New("tell requires briefing key")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer rollback(tx, &err)
	if _, err = scanTask(tx.QueryRowContext(ctx, "SELECT "+taskColumns+" FROM tasks WHERE goal_id=? AND id=?", ref.GoalID, ref.ID)); err != nil {
		return false, err
	}
	var runID int64
	err = tx.QueryRowContext(ctx, `SELECT id FROM runs WHERE goal_id=? AND task_id=? ORDER BY id DESC LIMIT 1`, ref.GoalID, ref.ID).Scan(&runID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrTellNotStarted
	}
	if err != nil {
		return false, err
	}
	const notes = ` FROM events e JOIN runs r ON e.run_id=r.id WHERE e.kind='note' AND CASE WHEN json_valid(e.payload) THEN json_extract(e.payload,'$.operator_message.key') END=?`
	var count int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*)`+notes+` AND r.goal_id=? AND r.task_id=?`, key, ref.GoalID, ref.ID).Scan(&count); err != nil {
		return false, err
	}
	if count > 0 {
		return false, nil
	}
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM (SELECT DISTINCT r.goal_id,r.task_id`+notes+`)`, key).Scan(&count); err != nil {
		return false, err
	}
	if count >= 3 {
		return false, fmt.Errorf("one briefing may tell at most 3 Tasks")
	}
	message := map[string]any{"operator_message": map[string]string{"by": by, "text": text, "via": "telegram", "key": key}}
	if err = appendNote(ctx, tx, runID, message, time.Now()); err != nil {
		return false, err
	}
	return true, tx.Commit()
}
