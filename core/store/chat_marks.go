package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func chatMark(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, key string) (bool, error) {
	var found bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM chat_marks WHERE key=?)`, key).Scan(&found)
	return found, err
}

// The caller holds the writer transaction across the existence test and insert.
func insertChatMark(ctx context.Context, tx *sql.Tx, key string, task graph.TaskRef, at time.Time) (bool, error) {
	found, err := chatMark(ctx, tx, key)
	if err != nil || found {
		return false, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO chat_marks(key,goal_id,task_id,at) VALUES(?,?,?,?)`, key, task.GoalID, task.ID, timestamp(at))
	return err == nil, err
}
