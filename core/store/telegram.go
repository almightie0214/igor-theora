package store

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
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

// TelegramRunRequest only accepts sent request keys in the same chat, never seeds.
func (s *Store) TelegramRunRequest(ctx context.Context, chat, message int64) (graph.TaskRef, int64, bool, error) {
	var ref graph.TaskRef
	var key string
	err := s.db.QueryRowContext(ctx, `SELECT goal_id,task_id,key FROM telegram_messages WHERE chat_id=? AND message_id=? AND message_id<>0 AND key LIKE 'request:%'`, chat, message).Scan(&ref.GoalID, &ref.ID, &key)
	if errors.Is(err, sql.ErrNoRows) {
		return ref, 0, false, nil
	}
	if err != nil {
		return ref, 0, false, err
	}
	prefix := "request:" + ref.GoalID + "/" + ref.ID + ":"
	if !strings.HasPrefix(key, prefix) {
		return ref, 0, false, nil
	}
	seq, err := strconv.ParseInt(strings.TrimPrefix(key, prefix), 10, 64)
	if err != nil || seq <= 0 {
		return ref, 0, false, nil
	}
	return ref, seq, true, nil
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
