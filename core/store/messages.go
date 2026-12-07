package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

func (s *Store) Tell(task, body string) (string, error) {
	status, _, err := s.tell("", task, body)
	return status, err
}
func (s *Store) TellFrom(conversation, task, body string) (int64, error) {
	_, mid, err := s.tell(conversation, task, body)
	return mid, err
}
func (s *Store) tell(conversation, task, body string) (string, int64, error) {
	var status string
	var mid int64
	err := s.write(func(tx *sql.Tx) error {
		err := tx.QueryRow(`INSERT INTO messages(task_id,body,recorded_at,conversation_id)
		SELECT id,?,?,nullif(?,'') FROM tasks WHERE id=? AND end_reason IS NOT 'passed'
		RETURNING id,(SELECT status FROM tasks WHERE tasks.id=messages.task_id)`, body, stamp(), conversation, task).Scan(&mid, &status)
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
		if err := harnessEvent(tx, task, 0, "", "message", "메시지 등록"); err != nil {
			return err
		}
		if conversation == "" {
			return nil
		}
		return conversationEvent(tx, conversation, "tell", "turn", fmt.Sprintf("%s 메시지 %d", task, mid), stamp(), map[string]any{"task": task, "message_id": mid})
	})
	return status, mid, err
}

func (s *Store) MessageDelivered(task string, mid int64) (*string, error) {
	var delivered *string
	err := s.db.QueryRow("SELECT delivered_at FROM messages WHERE task_id=? AND id=?", task, mid).Scan(&delivered)
	return delivered, err
}
func (s *Store) Withdraw(task string, mid int64) error {
	return s.write(func(tx *sql.Tx) error {
		var delivered *string
		if err := tx.QueryRow("SELECT delivered_at FROM messages WHERE id=? AND task_id=?", mid, task).Scan(&delivered); err != nil {
			return err
		}
		if delivered != nil {
			return errors.New("이미 전해짐")
		}
		if _, err := tx.Exec("DELETE FROM messages WHERE id=?", mid); err != nil {
			return err
		}
		return harnessEvent(tx, task, 0, "", "message", "메시지 거둠")
	})
}

type Message struct {
	ID   int64
	Body string
}

func pendingMessages(db queryer, task string) ([]Message, error) {
	return readRows(db, "SELECT rowid,body FROM messages WHERE task_id=? AND delivered_at IS NULL ORDER BY rowid", func(row *sql.Rows, m *Message) error {
		return row.Scan(&m.ID, &m.Body)
	}, task)
}

// BeginDelivery reserves the pending messages while their request is written to
// the transcript. Close the transaction before any further store operation.
func (s *Store) BeginDelivery(ctx context.Context, task string) ([]Message, func(recorded bool) error, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	rows, err := pendingMessages(tx, task)
	if err != nil || len(rows) == 0 {
		return nil, nil, errors.Join(err, tx.Rollback())
	}
	if _, err = tx.Exec("UPDATE messages SET delivered_at=? WHERE task_id=? AND delivered_at IS NULL", stamp(), task); err == nil {
		err = harnessEvent(tx, task, 0, "", "message", "메시지 전달")
	}
	if err != nil {
		return nil, nil, errors.Join(err, tx.Rollback())
	}
	return rows, func(recorded bool) error {
		if recorded {
			return s.commit(tx)
		}
		return tx.Rollback()
	}, nil
}
