package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

// TelegramMessage records an event key, including seeds with MessageID zero.
type TelegramMessage struct {
	Key               string
	ChatID, MessageID int64
	Task              graph.TaskRef
	SentAt            time.Time
}

func (s *Store) SaveTelegramMessage(ctx context.Context, m TelegramMessage) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO telegram_messages(key,chat_id,message_id,goal_id,task_id,sent_at) VALUES(?,?,?,?,?,?) ON CONFLICT(key) DO NOTHING`, m.Key, m.ChatID, m.MessageID, m.Task.GoalID, m.Task.ID, timestamp(m.SentAt))
	return err
}

func (s *Store) HasTelegramMessage(ctx context.Context, key string) (bool, error) {
	var found int
	err := s.db.QueryRowContext(ctx, `SELECT 1 FROM telegram_messages WHERE key=?`, key).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return found == 1, err
}

// TelegramQuestion only accepts a sent question in the same chat, never a seed.
func (s *Store) TelegramQuestion(ctx context.Context, chat, message int64) (graph.TaskRef, bool, error) {
	var ref graph.TaskRef
	err := s.db.QueryRowContext(ctx, `SELECT goal_id,task_id FROM telegram_messages WHERE chat_id=? AND message_id=? AND message_id<>0 AND key LIKE 'input:%'`, chat, message).Scan(&ref.GoalID, &ref.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return ref, false, nil
	}
	return ref, err == nil, err
}
