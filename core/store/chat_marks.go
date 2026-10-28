package store

import (
	"context"
	"database/sql"
	_ "embed"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

//go:embed notice_schema.sql
var noticeSchema string

// The object test and every dedicated installation effect share Open's writer lock.
func ensureNoticeSchema(ctx context.Context, tx *sql.Tx) error {
	var finalTable, oldView bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='chat_marks')`).Scan(&finalTable); err != nil {
		return err
	}
	if finalTable {
		return nil
	}
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='view' AND name='chat_marks' AND instr(sql,?)=0)`, "kind IN ('newchat','delivery')").Scan(&oldView); err != nil {
		return err
	}
	if oldView {
		if _, err := tx.ExecContext(ctx, `DROP TRIGGER IF EXISTS chat_marks_insert; DROP VIEW chat_marks`); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, noticeSchema); err != nil {
		return err
	}
	return addBriefTask(tx)
}

func chatMark(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, key string) (bool, error) {
	var found bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM chat_marks WHERE key=?)`, key).Scan(&found)
	return found, err
}

func (s *Store) HasChatMark(ctx context.Context, key string) (bool, error) {
	return chatMark(ctx, s.db, key)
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

func (s *Store) SaveChatMark(ctx context.Context, key string, task graph.TaskRef, at time.Time) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	if _, err = insertChatMark(ctx, tx, key, task, at); err != nil {
		return err
	}
	return tx.Commit()
}
