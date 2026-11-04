package store

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"net/http"
	"strings"
	"unicode/utf8"
)

type DesignAttachmentInfo struct {
	ID         int64
	Name, Mime string
	Size       int64
}

type DesignAttachment struct {
	ID, TurnID int64
	Name, Mime string
	Size       int64
	Data       []byte
}

type DesignAttachmentError struct{ Reason string }

func (e *DesignAttachmentError) Error() string { return "design attachment: " + e.Reason }

func checkDesignAttachments(attachments []DesignAttachment) error {
	if len(attachments) > 5 {
		return &DesignAttachmentError{Reason: "at most 5 files per turn"}
	}
	textBytes, totalBytes := 0, 0
	for _, a := range attachments {
		if len(a.Name) == 0 || len(a.Name) > 200 || strings.ContainsAny(a.Name, "/\\\x00") {
			return &DesignAttachmentError{Reason: "name must be 1–200 bytes without slash, backslash or NUL"}
		}
		if err := checkDesignAttachment(a); err != nil {
			return err
		}
		totalBytes += len(a.Data)
		if a.Mime == "text/plain" {
			textBytes += len(a.Data)
		}
	}
	if textBytes > 256*1024 {
		return &DesignAttachmentError{Reason: "text files exceed 256 KiB per turn"}
	}
	if totalBytes > 10*1024*1024 {
		return &DesignAttachmentError{Reason: "files exceed 10 MiB per turn"}
	}
	return nil
}

func checkDesignAttachment(a DesignAttachment) error {
	switch a.Mime {
	case "text/plain":
		if !utf8.Valid(a.Data) || bytes.IndexByte(a.Data, 0) >= 0 {
			return &DesignAttachmentError{Reason: "text must be UTF-8 without NUL"}
		}
	case "image/png", "image/jpeg":
		return CheckImage(a.Mime, a.Data)
	default:
		return &DesignAttachmentError{Reason: "MIME must be text/plain, image/png or image/jpeg"}
	}
	return nil
}

func CheckImage(mime string, data []byte) error {
	if mime != "image/png" && mime != "image/jpeg" {
		return &DesignAttachmentError{Reason: "MIME must be image/png or image/jpeg"}
	}
	if len(data) > 5*1024*1024 {
		return &DesignAttachmentError{Reason: "image exceeds 5 MiB"}
	}
	if http.DetectContentType(data) != mime {
		return &DesignAttachmentError{Reason: "image MIME does not match data"}
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return &DesignAttachmentError{Reason: "image configuration cannot be decoded"}
	}
	if cfg.Width > 2000 || cfg.Height > 2000 {
		return &DesignAttachmentError{Reason: "image dimensions exceed 2000 pixels"}
	}
	return nil
}

type designQuery interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func designTurnAttachments(ctx context.Context, q designQuery, turns []DesignDelivery) error {
	if len(turns) == 0 {
		return nil
	}
	ids := make([]int64, len(turns))
	byID := make(map[int64]int, len(turns))
	for i := range turns {
		ids[i], byID[turns[i].ID] = turns[i].ID, i
	}
	data, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	rows, err := q.QueryContext(ctx, `SELECT turn_id,id,name,mime,size FROM design_attachments WHERE turn_id IN (SELECT value FROM json_each(?)) ORDER BY turn_id,id`, string(data))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var turn int64
		var a DesignAttachmentInfo
		if err := rows.Scan(&turn, &a.ID, &a.Name, &a.Mime, &a.Size); err != nil {
			return err
		}
		i := byID[turn]
		turns[i].Attachments = append(turns[i].Attachments, a)
	}
	return rows.Err()
}

func (s *Store) DesignAttachments(ctx context.Context, chat int64) ([]DesignAttachment, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT a.id,a.turn_id,a.name,a.mime,a.size,a.data FROM design_attachments a JOIN design_turns t ON t.id=a.turn_id WHERE t.chat_id=? ORDER BY t.id,a.id`, chat)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []DesignAttachment
	for rows.Next() {
		var a DesignAttachment
		if err := rows.Scan(&a.ID, &a.TurnID, &a.Name, &a.Mime, &a.Size, &a.Data); err != nil {
			return nil, err
		}
		result = append(result, a)
	}
	return result, rows.Err()
}

func (s *Store) DesignAttachmentData(ctx context.Context, id int64) (DesignAttachment, error) {
	var a DesignAttachment
	err := s.db.QueryRowContext(ctx, `SELECT id,turn_id,name,mime,size,data FROM design_attachments WHERE id=?`, id).Scan(&a.ID, &a.TurnID, &a.Name, &a.Mime, &a.Size, &a.Data)
	return a, err
}

// Compares initial client intent before model defaults are resolved; admission repeats the lookup under the writer lock so concurrent first requests create one input.
func (s *Store) FindDesignRequest(ctx context.Context, chat, source int64, answers []DesignAnswer, input DesignTurnInput) (d DesignDelivery, err error) {
	if err = checkDesignUserRequest(input.RequestID); err != nil {
		return d, err
	}
	if err = checkDesignAttachments(input.Attachments); err != nil {
		return d, err
	}
	hash, err := designRequestHash(chat, input)
	if source != 0 {
		hash, err = designChoiceHash(chat, source, answers, input)
	}
	if err != nil {
		return d, err
	}
	if input.RequestID == "" {
		return d, sql.ErrNoRows
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return d, err
	}
	defer rollback(tx, &err)
	d, err = designRequestTurn(ctx, tx, input.RequestID, hash)
	if err != nil {
		return d, err
	}
	return d, tx.Commit()
}

type DesignInputState struct {
	QueuePaused                         bool
	CurrentRun                          int64
	RegisteringTurnID, LastDesignTurnID *int64
}

func (s *Store) DesignInputState(ctx context.Context, chat int64) (state DesignInputState, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT queue_paused,registering_turn_id,last_design_turn_id,COALESCE((SELECT r.id FROM design_turns t JOIN runs r ON r.id=t.run_id WHERE t.chat_id=design_chats.id AND r.status='running' ORDER BY r.id DESC LIMIT 1),0) FROM design_chats WHERE id=?`, chat).Scan(&state.QueuePaused, &state.RegisteringTurnID, &state.LastDesignTurnID, &state.CurrentRun)
	return state, err
}
