package store

import (
	"context"
	"database/sql"
	"fmt"
)

const taskChatUnfinished = `(c.task_goal_id<>'' OR c.task_id<>'') AND NOT EXISTS(
 SELECT 1 FROM tasks task WHERE task.goal_id=c.task_goal_id AND task.id=c.task_id
 AND (task.status='done' OR (task.status='blocked' AND substr(COALESCE(task.blocked_reason,''),1,8)='closed: ')))`

// Columns precede indexes and the trigger in one writer transaction, including on old databases.
func ensureTaskChatSchema(ctx context.Context, tx *sql.Tx) error {
	for _, column := range []struct{ table, name, definition string }{
		{"design_chats", "task_goal_id", "TEXT NOT NULL DEFAULT ''"},
		{"design_chats", "task_id", "TEXT NOT NULL DEFAULT ''"},
		{"design_chats", "context_version", "INTEGER NOT NULL DEFAULT 0"},
		{"design_turns", "task_question_seq", "INTEGER REFERENCES events(seq)"},
	} {
		var found bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pragma_table_info(?) WHERE name=?)`, column.table, column.name).Scan(&found); err != nil {
			return err
		}
		if !found {
			if _, err := tx.ExecContext(ctx, "ALTER TABLE "+column.table+" ADD COLUMN "+column.name+" "+column.definition); err != nil {
				return fmt.Errorf("add task chat column: %w", err)
			}
		}
	}
	for _, query := range []string{
		`CREATE UNIQUE INDEX IF NOT EXISTS task_chat_task ON design_chats(task_goal_id,task_id) WHERE task_goal_id<>'' AND task_id<>''`,
		`CREATE UNIQUE INDEX IF NOT EXISTS task_chat_question ON design_turns(task_question_seq) WHERE task_question_seq IS NOT NULL`,
		`CREATE TRIGGER IF NOT EXISTS task_chat_delete BEFORE DELETE ON design_chats WHEN EXISTS(SELECT 1 FROM design_chats c WHERE c.id=OLD.id AND ` + taskChatUnfinished + `) BEGIN SELECT RAISE(ABORT,'task chat belongs to an unfinished task'); END`,
	} {
		if _, err := tx.ExecContext(ctx, query); err != nil {
			return fmt.Errorf("install task chat schema: %w", err)
		}
	}
	return nil
}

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
