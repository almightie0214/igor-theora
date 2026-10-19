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

func designChoiceHash(chat, source int64, option string, input DesignTurnInput) (string, error) {
	if input.RequestID == "" || source <= 0 || chat <= 0 || len(input.Attachments) != 0 || (input.Mode != "" && input.Mode != "send") {
		return "", errors.New("design choice answer requires chat, source, request id and no attachments or queue mode")
	}
	hash, err := designRequestHash(chat, input)
	if err != nil {
		return "", err
	}
	intent, err := json.Marshal([]any{"choice", hash, source, option})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(intent)
	return hex.EncodeToString(sum[:]), nil
}

// AnswerDesignChoice consumes a question and creates its highest-priority input
// under one writer lock. It never invokes the deletion confirmation consumer.
// input.Text is free text; an option answer instead requires it to be empty.
func (s *Store) AnswerDesignChoice(ctx context.Context, chat, source int64, option string, input DesignTurnInput, at time.Time) (d DesignDelivery, err error) {
	hash, err := designChoiceHash(chat, source, option, input)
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
	text, err := designChoiceText(source, raw, option, input.Text)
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

func designChoiceText(source int64, raw, option, text string) (string, error) {
	if len(text) > 32768 || (option == "" && strings.TrimSpace(text) == "") || (option != "" && text != "") {
		return "", errors.New("design answer requires exactly one option or nonblank free text within 32 KiB")
	}
	var choice struct {
		Options []struct {
			ID string `json:"id"`
		} `json:"options"`
	}
	if err := json.Unmarshal([]byte(raw), &choice); err != nil {
		return "", fmt.Errorf("read design question: %w", err)
	}
	if option != "" {
		found := false
		for _, item := range choice.Options {
			found = found || item.ID == option
		}
		if !found {
			return "", errors.New("design answer option is not in the question")
		}
		text = "option: " + option
	}
	return fmt.Sprintf("# Choice answer · source %d\n%s\n\n# Question\n%s", source, text, raw), nil
}
