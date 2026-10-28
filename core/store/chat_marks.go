package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

// HandoverKeys includes completed tasks: an instruction can finish a task before its report.
func (s *Store) HandoverKeys(ctx context.Context, task graph.TaskRef) ([]string, error) {
	prefix := "handover:" + task.GoalID + "/" + task.ID + ":"
	rows, err := s.db.QueryContext(ctx, `SELECT m.key FROM chat_marks m JOIN design_turns t ON t.request_id=m.key WHERE substr(m.key,1,length(?))=? ORDER BY t.id`, prefix, prefix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var keys []string
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	return keys, rows.Err()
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
