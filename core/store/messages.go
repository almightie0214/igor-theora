package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/almightie0214/igor-theora/core/lang"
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
		SELECT id,?,?,nullif(?,'') FROM tasks WHERE id=? AND coalesce(end_reason,'') NOT IN ('passed','no_progress')
		RETURNING id,(SELECT status FROM tasks WHERE tasks.id=messages.task_id)`, body, stamp(), conversation, task).Scan(&mid, &status)
		if errors.Is(err, sql.ErrNoRows) {
			t, err := readTaskRun(tx, task)
			if err != nil {
				return err
			}
			if t != nil {
				return t.Finished(task)
			}
			return lang.Errorf("없는 Task: %s", task)
		}
		if err != nil {
			return err
		}
		if err := harnessEvent(tx, task, 0, "", "message", lang.Say("메시지 등록")); err != nil {
			return err
		}
		if conversation == "" {
			return nil
		}
		return conversationEvent(tx, conversation, "tell", "turn", lang.Say("%s 메시지 %d", task, mid), stamp(), map[string]any{"task": task, "message_id": mid})
	})
	if err != nil {
		return "", 0, err
	}
	// Without a run they wait for the next one.
	if _, err := s.signalRun("told", task); err != nil {
		return status, mid, lang.Errorf("말은 적었지만 총괄 모델을 깨우지 못했습니다. 조각이 끝나거나 물을 때 전해집니다: %w", err)
	}
	return status, mid, nil
}

// Told reports whether the person said something that the Task was not given yet.
func (s *Store) Told(task string) (told bool, err error) {
	err = s.db.QueryRow("SELECT EXISTS(SELECT 1 FROM messages WHERE task_id=? AND delivered_at IS NULL)", task).Scan(&told)
	return told, err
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
			return lang.Errorf("이미 전해짐")
		}
		if _, err := tx.Exec("DELETE FROM messages WHERE id=?", mid); err != nil {
			return err
		}
		return harnessEvent(tx, task, 0, "", "message", lang.Say("메시지 거둠"))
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
		err = harnessEvent(tx, task, 0, "", "message", lang.Say("메시지 전달"))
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
