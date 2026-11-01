package store

import (
	"context"
	"database/sql"
)

const taskChatUnfinished = `(c.task_goal_id<>'' OR c.task_id<>'') AND NOT EXISTS(
 SELECT 1 FROM tasks task WHERE task.goal_id=c.task_goal_id AND task.id=c.task_id
 AND (task.status='done' OR (task.status='blocked' AND substr(COALESCE(task.blocked_reason,''),1,8)='closed: ')))`

func checkTaskChatDelete(ctx context.Context, tx *sql.Tx, id int64) error {
	var unfinished bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM design_chats c WHERE c.id=? AND `+taskChatUnfinished+`)`, id).Scan(&unfinished); err != nil {
		return err
	}
	if unfinished {
		return ErrTaskChatUnfinished
	}
	return nil
}
