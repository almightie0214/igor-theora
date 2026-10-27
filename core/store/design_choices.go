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

	"github.com/almightie0214/igor-theora/core/lang"
)

var (
	ErrDesignChoicePending = errors.New("answer the pending design question before changing this chat")
	ErrDesignChoiceStale   = errors.New("design question is absent, foreign or already answered")
)

const designChoicePending = `q.decision IS NOT NULL AND q.choice_closed_at IS NULL AND NOT EXISTS(SELECT 1 FROM design_turns b WHERE b.kind='answer' AND b.source_turn_id=q.id)`

func (s *Store) DesignChoiceChats(ctx context.Context) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT c.id FROM design_chats c WHERE c.kind<>'telegram' AND EXISTS(SELECT 1 FROM design_turns q WHERE q.chat_id=c.id AND `+designChoicePending+`) ORDER BY c.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	chats := make([]int64, 0)
	for rows.Next() {
		var chat int64
		if err := rows.Scan(&chat); err != nil {
			return nil, err
		}
		chats = append(chats, chat)
	}
	return chats, rows.Err()
}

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
	if err := checkDesignUserRequest(input.RequestID); err != nil {
		return "", err
	}
	if input.RequestID == "" || source <= 0 || chat <= 0 || (input.Mode != "" && input.Mode != "send") {
		return "", errors.New("design choice answer requires chat, source, request id and no queue mode")
	}
	remaining := len(input.Attachments)
	for _, answer := range answers {
		if answer.Files < 0 || answer.Files > remaining {
			return "", errors.New("design answer file counts do not match attachments")
		}
		remaining -= answer.Files
	}
	if remaining != 0 {
		return "", errors.New("design answer file counts do not match attachments")
	}
	if err := checkDesignAttachments(input.Attachments); err != nil {
		return "", err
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
	// Retries precede lifecycle and question checks, even after completion.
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
	text, err := designChoiceText(raw, answers, input.Attachments)
	if err != nil {
		return d, err
	}
	input.Model, err = designInputSnapshot(ctx, tx, c, input)
	if err != nil {
		return d, err
	}
	id, err := insertDesignChoice(ctx, tx, chat, source, text, hash, answers, input, at)
	if err != nil {
		return d, err
	}
	if err = finishDesignChoice(ctx, tx, c, source, id, input.Model, answers, at); err != nil {
		return d, err
	}
	d, err = designDelivery(ctx, tx, id)
	if err != nil {
		return d, err
	}
	return d, tx.Commit()
}

func (s *Store) CloseDesignChoice(ctx context.Context, chat, source int64, at time.Time) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	if _, err = designChatForWrite(ctx, tx, chat); err != nil {
		return err
	}
	var closed sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT q.choice_closed_at FROM design_turns q WHERE q.id=? AND q.chat_id=? AND q.decision IS NOT NULL AND NOT EXISTS(SELECT 1 FROM design_turns b WHERE b.kind='answer' AND b.source_turn_id=q.id)`, source, chat).Scan(&closed)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrDesignChoiceStale
	}
	if err != nil {
		return err
	}
	if !closed.Valid {
		if _, err = tx.ExecContext(ctx, `UPDATE design_turns SET choice_closed_at=? WHERE id=?`, timestamp(at), source); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func insertDesignChoice(ctx context.Context, tx *sql.Tx, chat, source int64, text, hash string, answers []DesignAnswer, input DesignTurnInput, at time.Time) (int64, error) {
	raw, err := json.Marshal(answers)
	if err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO design_turns(chat_id,kind,text,model,created_at,delivery,request_id,request_hash,accepts_choices,source_turn_id,answers) VALUES(?,'answer',?,?,?,'ready',?,?,?,?,?)`, chat, text, input.Model, timestamp(at), input.RequestID, hash, input.AcceptsChoices, source, string(raw))
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	return id, insertDesignAttachments(ctx, tx, id, input.Attachments)
}

type DesignAnswer struct {
	OptionID string `json:"option_id,omitempty"`
	Text     string `json:"text,omitempty"`
	Files    int    `json:"files,omitempty"`
}

func designChoiceText(raw string, answers []DesignAnswer, files []DesignAttachment) (string, error) {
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
		if answer.OptionID == "" && answer.Text == "" && answer.Files == 0 {
			return "", errors.New("design answer requires an option, text or attachments")
		}
		if answer.Text != "" && strings.TrimSpace(answer.Text) == "" {
			return "", errors.New("design answer text must not be blank")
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
			if answer.Text != "" {
				text += " — " + answer.Text
			}
		}
		total += len(answer.Text)
		if total > 32768 {
			return "", errors.New("design answer text exceeds 32 KiB")
		}
		text = designAnswerFileText(text, files[:answer.Files])
		files = files[answer.Files:]
		lines = append(lines, choice.Questions[i].Title+": "+strings.ReplaceAll(text, "\n", "\n  "))
	}
	return strings.Join(lines, "\n"), nil
}

func designAnswerFileText(text string, files []DesignAttachment) string {
	if len(files) == 0 {
		return text
	}
	names := make([]string, 0, len(files))
	for _, file := range files {
		names = append(names, file.Name)
	}
	if text != "" {
		text += " "
	}
	return text + fmt.Sprintf(lang.Text(lang.Current(), "(첨부: %s)"), strings.Join(names, ", "))
}
