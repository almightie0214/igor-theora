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

// Includes seeds, which have MessageID zero.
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

func (s *Store) TelegramMessageKnown(ctx context.Context, chat, message int64) (bool, error) {
	var found int
	err := s.db.QueryRowContext(ctx, `SELECT 1 FROM telegram_messages WHERE chat_id=? AND message_id=? AND message_id<>0`, chat, message).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return found == 1, err
}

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

func (s *Store) TelegramAssistantAsk(ctx context.Context, chat, message int64) (run, seq int64, found bool, err error) {
	var key string
	err = s.db.QueryRowContext(ctx, `SELECT key FROM telegram_messages WHERE chat_id=? AND message_id=? AND message_id<>0 AND key LIKE 'assistant-ask:%'`, chat, message).Scan(&key)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, false, nil
	}
	if err != nil {
		return 0, 0, false, err
	}
	parts := strings.Split(key, ":")
	if len(parts) != 3 {
		return 0, 0, false, nil
	}
	run, err = strconv.ParseInt(parts[1], 10, 64)
	if err != nil || run <= 0 {
		return 0, 0, false, nil
	}
	seq, err = strconv.ParseInt(parts[2], 10, 64)
	return run, seq, err == nil && seq > 0, nil
}

func (s *Store) TelegramAssistantChat(ctx context.Context, chat, message int64) (id int64, found bool, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT COALESCE(t.chat_id,0)
 FROM telegram_messages m LEFT JOIN design_turns t
 ON m.key='assistant-out:'||t.id OR (m.key LIKE 'handover-sent:%' AND t.request_id='handover:'||substr(m.key,15))
 OR (m.key LIKE 'handover-paused:%' AND t.request_id='handover:'||substr(m.key,17))
 WHERE m.chat_id=? AND m.message_id=? AND m.message_id<>0
 AND (m.key LIKE 'handover-sent:%' OR m.key LIKE 'handover-paused:%' OR m.key LIKE 'assistant-out:%')`, chat, message).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	return id, err == nil, err
}

// HandoverKeys includes completed tasks: a sent instruction can finish the task before its report.
func (s *Store) HandoverKeys(ctx context.Context, task graph.TaskRef) ([]string, error) {
	prefix := "handover:" + task.GoalID + "/" + task.ID + ":"
	rows, err := s.db.QueryContext(ctx, `SELECT m.key FROM telegram_messages m JOIN design_turns t ON t.request_id=m.key WHERE substr(m.key,1,length(?))=? ORDER BY t.id`, prefix, prefix)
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

func (s *Store) TelegramQuestion(ctx context.Context, chat, message int64) (graph.TaskRef, bool, error) {
	var ref graph.TaskRef
	err := s.db.QueryRowContext(ctx, `SELECT goal_id,task_id FROM telegram_messages WHERE chat_id=? AND message_id=? AND message_id<>0 AND key LIKE 'input:%'`, chat, message).Scan(&ref.GoalID, &ref.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return ref, false, nil
	}
	return ref, err == nil, err
}
