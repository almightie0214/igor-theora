package store

import (
	"database/sql"
	"errors"
	"fmt"
)

func (s *Store) Tell(task, body string) (string, error) {
	var status string
	err := s.write(func(tx *sql.Tx) error {
		err := tx.QueryRow(`INSERT INTO messages(task_id,body,recorded_at)
		SELECT id,?,? FROM tasks WHERE id=? AND end_reason IS NOT 'passed'
		RETURNING (SELECT status FROM tasks WHERE id=task_id)`, body, stamp(), task).Scan(&status)
		if errors.Is(err, sql.ErrNoRows) {
			var exists bool
			if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM tasks WHERE id=?)", task).Scan(&exists); err != nil {
				return err
			}
			if exists {
				return fmt.Errorf("이미 착륙한 Task: %s", task)
			}
			return fmt.Errorf("없는 Task: %s", task)
		}
		if err != nil {
			return err
		}
		return harnessEvent(tx, task, 0, "", "message", "메시지 등록")
	})
	return status, err
}

type Message struct {
	ID   int64
	Body string
}

func (s *Store) PendingMessages(task string) ([]Message, error) {
	return pendingMessages(s.db, task)
}

func pendingMessages(db queryer, task string) ([]Message, error) {
	return readRows(db, task, "SELECT rowid,body FROM messages WHERE task_id=? AND delivered_at IS NULL ORDER BY rowid", func(row *sql.Rows, m *Message) error {
		return row.Scan(&m.ID, &m.Body)
	})
}

func (s *Store) Delivered(task string, through int64) error {
	return s.write(func(tx *sql.Tx) error {
		res, err := tx.Exec("UPDATE messages SET delivered_at=? WHERE task_id=? AND rowid<=? AND delivered_at IS NULL", stamp(), task, through)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil || n == 0 {
			return err
		}
		return harnessEvent(tx, task, 0, "", "message", "메시지 전달")
	})
}
