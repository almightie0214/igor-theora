package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
)

const BriefGoal = "theora-briefer"
const BriefTask = "briefer"

var ErrBriefingFull = errors.New("앞의 질문을 처리 중입니다")

type Briefing struct {
	ID, ChatID, MessageID, RunID  int64
	Text, Answer, Error           string
	CreatedAt, AnsweredAt, SentAt time.Time
}

func addBriefTask(db *sql.DB) (err error) {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	at := timestamp(time.Now())
	if _, err = tx.Exec(`INSERT INTO goals(id,title,spec,created_at) VALUES(?,?,?,?) ON CONFLICT(id) DO NOTHING`, BriefGoal, "Telegram briefings", "Reserved for brief runs", at); err != nil {
		return err
	}
	if _, err = tx.Exec(`INSERT INTO tasks(goal_id,id,title,spec,status,blocked_reason,created_at,updated_at) VALUES(?,?,?,?,'blocked','closed: reserved for brief runs',?,?) ON CONFLICT(goal_id,id) DO NOTHING`, BriefGoal, BriefTask, "Telegram briefings", "Reserved for brief runs", at, at); err != nil {
		return err
	}
	return tx.Commit()
}

// Deduplicate before the cap so a retry of an admitted message is not refused as full.
func (s *Store) AddBriefing(ctx context.Context, chat, message int64, text string, at time.Time) (added bool, err error) {
	if strings.TrimSpace(text) == "" || at.IsZero() {
		return false, errors.New("briefing requires text and creation time")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer rollback(tx, &err)
	var count int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM briefings WHERE chat_id=? AND message_id=?`, chat, message).Scan(&count); err != nil {
		return false, err
	}
	if count != 0 {
		return false, nil
	}
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM briefings WHERE chat_id=? AND answer IS NULL AND error='' AND created_at>?`, chat, timestamp(at.Add(-10*time.Minute))).Scan(&count); err != nil {
		return false, err
	}
	if count >= 3 {
		return false, ErrBriefingFull
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO briefings(chat_id,message_id,text,created_at) VALUES(?,?,?,?)`, chat, message, text, timestamp(at))
	if err != nil {
		return false, err
	}
	return true, tx.Commit()
}

func (s *Store) HasBriefing(ctx context.Context, chat, message int64) (bool, error) {
	var found bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM briefings WHERE chat_id=? AND message_id=?)`, chat, message).Scan(&found)
	return found, err
}

func (s *Store) PendingBriefing(ctx context.Context, at time.Time) (*Briefing, error) {
	rows, err := s.briefings(ctx, `answer IS NULL AND error='' AND created_at>? ORDER BY id LIMIT 1`, timestamp(at.Add(-10*time.Minute)))
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return &rows[0], nil
}

func (s *Store) AnswerBriefing(ctx context.Context, id, runID int64, text string, at time.Time) error {
	if strings.TrimSpace(text) == "" {
		return errors.New("briefing answer must not be empty")
	}
	res, err := s.db.ExecContext(ctx, `UPDATE briefings SET answer=?,answered_at=?,run_id=? WHERE id=?`, text, timestamp(at), runID, id)
	return affected(res, err, "answer briefing")
}

func (s *Store) FailBriefing(ctx context.Context, id int64, text string) error {
	if strings.TrimSpace(text) == "" || strings.ContainsAny(text, "\r\n") {
		return errors.New("briefing error must be one nonempty line")
	}
	_, err := s.db.ExecContext(ctx, `UPDATE briefings SET error=? WHERE id=? AND answer IS NULL AND sent_at IS NULL`, text, id)
	return err
}

func (s *Store) UnsentBriefings(ctx context.Context, chat int64, at time.Time) ([]Briefing, error) {
	return s.briefings(ctx, `chat_id=? AND sent_at IS NULL AND (answer IS NOT NULL OR error!='' OR created_at<=?) ORDER BY id`, chat, timestamp(at.Add(-10*time.Minute)))
}

func (s *Store) MarkBriefingSent(ctx context.Context, id int64, at time.Time, timeout bool) error {
	text := ""
	if timeout {
		text = lang.Text(lang.Current(), "보고자가 답하지 못했습니다(시간 초과)")
	}
	_, err := s.db.ExecContext(ctx, `UPDATE briefings SET sent_at=?,error=CASE WHEN ?!='' THEN ? ELSE error END WHERE id=? AND sent_at IS NULL`, timestamp(at), text, text, id)
	return err
}

func (s *Store) RecentBriefings(ctx context.Context, chat int64, at time.Time) ([]Briefing, error) {
	rows, err := s.briefings(ctx, `chat_id=? AND answer IS NOT NULL AND created_at>=? ORDER BY id DESC LIMIT 10`, chat, timestamp(at.Add(-24*time.Hour)))
	for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
		rows[i], rows[j] = rows[j], rows[i]
	}
	return rows, err
}

func (s *Store) briefings(ctx context.Context, where string, args ...any) ([]Briefing, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,chat_id,message_id,text,created_at,COALESCE(run_id,0),COALESCE(answer,''),COALESCE(answered_at,''),COALESCE(sent_at,''),error FROM briefings WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Briefing{}
	for rows.Next() {
		var b Briefing
		var created, answered, sent string
		if err := rows.Scan(&b.ID, &b.ChatID, &b.MessageID, &b.Text, &created, &b.RunID, &b.Answer, &answered, &sent, &b.Error); err != nil {
			return nil, err
		}
		for _, entry := range []struct {
			text   string
			target *time.Time
		}{{created, &b.CreatedAt}, {answered, &b.AnsweredAt}, {sent, &b.SentAt}} {
			if entry.text == "" {
				continue
			}
			*entry.target, err = time.Parse(time.RFC3339, entry.text)
			if err != nil {
				return nil, fmt.Errorf("briefing timestamp: %w", err)
			}
		}
		result = append(result, b)
	}
	return result, rows.Err()
}
