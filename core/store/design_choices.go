package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrDesignChoicePending = errors.New("answer the pending design question before changing this chat")
	ErrDesignChoiceStale   = errors.New("design question is absent, foreign or already answered")
)

const designChoicePending = `q.decision IS NOT NULL AND NOT EXISTS(SELECT 1 FROM design_turns b WHERE b.kind='answer' AND b.source_turn_id=q.id)`

func checkDesignChoice(ctx context.Context, tx *sql.Tx, chat int64) error {
	var pending bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM design_turns q WHERE q.chat_id=? AND `+designChoicePending+`)`, chat).Scan(&pending); err != nil {
		return err
	}
	if pending {
		return ErrDesignChoicePending
	}
	return nil
}

func designQueueForWrite(ctx context.Context, tx *sql.Tx, chat int64, action string) error {
	if _, err := designChatForWrite(ctx, tx, chat); err != nil {
		return err
	}
	if action == "cancel" || action == "claim" {
		return nil
	}
	return checkDesignChoice(ctx, tx, chat)
}

func nullableDesignChoice(raw json.RawMessage) any {
	if raw == nil {
		return nil
	}
	return string(raw)
}

func designChoiceHash(chat, source int64, answers []DesignAnswer, input DesignTurnInput) (string, error) {
	if input.RequestID == "" || source <= 0 || chat <= 0 || len(input.Attachments) != 0 || (input.Mode != "" && input.Mode != "send") {
		return "", errors.New("design choice answer requires chat, source, request id and no attachments or queue mode")
	}
	hash, err := designRequestHash(chat, input)
	if err != nil {
		return "", err
	}
	intent, err := json.Marshal([]any{"choice", hash, source, answers})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(intent)
	return hex.EncodeToString(sum[:]), nil
}

// AnswerDesignChoice consumes one card of questions and creates its
// highest-priority input under one writer lock. It never invokes the deletion
// confirmation consumer.
func (s *Store) AnswerDesignChoice(ctx context.Context, chat, source int64, answers []DesignAnswer, input DesignTurnInput, at time.Time) (d DesignDelivery, err error) {
	hash, err := designChoiceHash(chat, source, answers, input)
	if err != nil {
		return d, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return d, err
	}
	defer rollback(tx, &err)
	// Request retries precede lifecycle and question checks, even after completion.
	if _, err = tx.ExecContext(ctx, `UPDATE design_chats SET id=id WHERE id=?`, chat); err != nil {
		return d, err
	}
	d, err = designRequestTurn(ctx, tx, input.RequestID, hash)
	if err == nil {
		return d, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return d, err
	}
	c, err := designChatForWrite(ctx, tx, chat)
	if err != nil {
		return d, err
	}
	var raw string
	err = tx.QueryRowContext(ctx, `SELECT q.decision FROM design_turns q WHERE q.id=? AND q.chat_id=? AND q.answer IS NOT NULL AND q.error='' AND `+designChoicePending, source, chat).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return d, ErrDesignChoiceStale
	}
	if err != nil {
		return d, err
	}
	text, err := designChoiceText(raw, answers)
	if err != nil {
		return d, err
	}
	input.Model, err = designInputSnapshot(ctx, tx, c, input)
	if err != nil {
		return d, err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO design_turns(chat_id,kind,text,model,created_at,delivery,request_id,request_hash,accepts_choices,source_turn_id) VALUES(?,'answer',?,?,?,'ready',?,?,?,?)`, chat, text, input.Model, timestamp(at), input.RequestID, hash, input.AcceptsChoices, source)
	if err != nil {
		return d, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return d, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE design_chats SET updated_at=?,queue_paused=0 WHERE id=?`, timestamp(at), chat); err != nil {
		return d, err
	}
	d, err = designDelivery(ctx, tx, id)
	if err != nil {
		return d, err
	}
	return d, tx.Commit()
}

// DesignAnswer answers one question with exactly one of an option id or text.
type DesignAnswer struct {
	OptionID string `json:"option_id,omitempty"`
	Text     string `json:"text,omitempty"`
}

func designChoiceText(raw string, answers []DesignAnswer) (string, error) {
	var choice struct {
		Questions []struct {
			Title   string `json:"title"`
			Options []struct {
				ID    string `json:"id"`
				Label string `json:"label"`
			} `json:"options"`
		} `json:"questions"`
	}
	if err := json.Unmarshal([]byte(raw), &choice); err != nil {
		return "", fmt.Errorf("read design question: %w", err)
	}
	if len(answers) != len(choice.Questions) {
		return "", errors.New("design answer requires one answer per question")
	}
	total, lines := 0, make([]string, 0, len(answers))
	for i, answer := range answers {
		if (answer.OptionID == "") == (answer.Text == "") {
			return "", errors.New("design answer requires exactly one option or nonblank free text")
		}
		text := answer.Text
		if answer.OptionID != "" {
			text = ""
			for _, option := range choice.Questions[i].Options {
				if option.ID == answer.OptionID {
					text = option.Label
				}
			}
			if text == "" {
				return "", errors.New("design answer option is not in the question")
			}
		} else if strings.TrimSpace(text) == "" {
			return "", errors.New("design answer requires exactly one option or nonblank free text")
		}
		total += len(answer.Text)
		if total > 32768 {
			return "", errors.New("design answer text exceeds 32 KiB")
		}
		lines = append(lines, choice.Questions[i].Title+": "+strings.ReplaceAll(text, "\n", "\n  "))
	}
	return strings.Join(lines, "\n"), nil
}
