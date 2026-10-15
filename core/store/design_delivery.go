package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"
)

var (
	ErrDesignRequestChanged = errors.New("design request id has different initial intent")
	ErrDesignQueueChanged   = errors.New("design queue version or unexecuted state changed")
)

// DesignDelivery keeps the admission snapshot separate from execution metadata.
type DesignDelivery struct {
	DesignTurn
	Delivery, RequestID          string
	EditVersion                  int64
	AcceptsChoices               bool
	PreviousTurnID, SourceTurnID *int64
}

func designInputDelivery(pending bool, mode string) (string, error) {
	if !pending {
		return "ready", nil
	}
	switch mode {
	case "queue":
		return "queued", nil
	case "steer":
		return "steer", nil
	default:
		return "", ErrDesignTurnPending
	}
}

func designQueueUnexecuted(d DesignDelivery) bool {
	return d.RunID == 0 && d.AnsweredAt.IsZero() && d.Answer == "" && d.Error == ""
}

func designQueueRepeated(d DesignDelivery, version int64, action string) bool {
	if d.EditVersion <= 0 || d.EditVersion-1 != version || !designQueueUnexecuted(d) {
		return false
	}
	return (action == "cancel" && d.Delivery == "cancelled") || (action == "promote" && (d.Delivery == "ready" || d.Delivery == "steer"))
}

func checkDesignQueue(d DesignDelivery, version int64, action string) error {
	if d.EditVersion != version || !designQueueUnexecuted(d) {
		return ErrDesignQueueChanged
	}
	if d.Delivery == "queued" {
		return nil
	}
	if action == "claim" && (d.Delivery == "ready" || d.Delivery == "steer") {
		return nil
	}
	return ErrDesignQueueChanged
}

func designRequestHash(chat int64, input DesignTurnInput) (string, error) {
	mode := input.Mode
	if mode == "" {
		mode = "send"
	}
	if chat < 0 || (mode != "send" && mode != "queue" && mode != "steer") || (mode != "send" && input.RequestID == "") {
		return "", errors.New("design input requires a valid chat, mode and request id")
	}
	if input.RequestID == "" {
		return "", nil
	}
	var model any
	if input.RequestedModel != nil {
		if !json.Valid(input.RequestedModel) {
			return "", errors.New("design requested model must be JSON")
		}
		decoder := json.NewDecoder(bytes.NewReader(input.RequestedModel))
		decoder.UseNumber()
		if err := decoder.Decode(&model); err != nil {
			return "", err
		}
	}
	type file struct{ Name, Mime, Digest string }
	files := make([]file, 0, len(input.Attachments))
	for _, a := range input.Attachments {
		sum := sha256.Sum256(a.Data)
		files = append(files, file{a.Name, a.Mime, hex.EncodeToString(sum[:])})
	}
	data, err := json.Marshal(struct {
		Chat                         int64
		Mode, Text                   string
		Model                        any
		ModelPresent, AcceptsChoices bool
		Files                        []file
	}{chat, mode, input.Text, model, input.RequestedModel != nil, input.AcceptsChoices, files})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func designRequestTurn(ctx context.Context, tx *sql.Tx, request, hash string) (DesignDelivery, error) {
	var id int64
	var stored string
	if err := tx.QueryRowContext(ctx, `SELECT id,request_hash FROM design_turns WHERE request_id=?`, request).Scan(&id, &stored); err != nil {
		return DesignDelivery{}, err
	}
	if hash != stored {
		return DesignDelivery{}, ErrDesignRequestChanged
	}
	return designDelivery(ctx, tx, id)
}

func designDelivery(ctx context.Context, tx *sql.Tx, id int64) (DesignDelivery, error) {
	var d DesignDelivery
	turns, err := designTurns(ctx, tx, `t.id=?`, id)
	if err != nil {
		return d, err
	}
	if len(turns) == 0 {
		return d, sql.ErrNoRows
	}
	d.DesignTurn = turns[0]
	err = tx.QueryRowContext(ctx, `SELECT delivery,request_id,edit_version,accepts_choices,previous_turn_id,source_turn_id FROM design_turns WHERE id=?`, id).Scan(&d.Delivery, &d.RequestID, &d.EditVersion, &d.AcceptsChoices, &d.PreviousTurnID, &d.SourceTurnID)
	return d, err
}

func insertDesignAttachments(ctx context.Context, tx *sql.Tx, turn int64, files []DesignAttachment) error {
	for _, a := range files {
		if _, err := tx.ExecContext(ctx, `INSERT INTO design_attachments(turn_id,name,mime,size,data) VALUES(?,?,?,?,COALESCE(?,X''))`, turn, a.Name, a.Mime, len(a.Data), a.Data); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) EditDesignQueue(ctx context.Context, chat, turn, version int64, input DesignTurnInput, at time.Time) (DesignDelivery, error) {
	if err := checkDesignTurnInput(input); err != nil {
		return DesignDelivery{}, err
	}
	return s.changeDesignQueue(ctx, chat, turn, version, "edit", input, 0, at)
}

func (s *Store) CancelDesignQueue(ctx context.Context, chat, turn, version int64, at time.Time) (DesignDelivery, error) {
	return s.changeDesignQueue(ctx, chat, turn, version, "cancel", DesignTurnInput{}, 0, at)
}

func (s *Store) PromoteDesignQueue(ctx context.Context, chat, turn, version int64, at time.Time) (DesignDelivery, error) {
	return s.changeDesignQueue(ctx, chat, turn, version, "promote", DesignTurnInput{}, 0, at)
}

// ClaimDesignQueue is the versioned storage primitive; dispatch policy is separate.
func (s *Store) ClaimDesignQueue(ctx context.Context, chat, turn, version, run int64, at time.Time) (DesignDelivery, error) {
	if run <= 0 {
		return DesignDelivery{}, errors.New("design claim requires a run")
	}
	return s.changeDesignQueue(ctx, chat, turn, version, "claim", DesignTurnInput{}, run, at)
}

func (s *Store) changeDesignQueue(ctx context.Context, chat, turn, version int64, action string, input DesignTurnInput, run int64, at time.Time) (d DesignDelivery, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return d, err
	}
	defer rollback(tx, &err)
	if _, err = designChatForWrite(ctx, tx, chat); err != nil {
		return d, err
	}
	d, err = designDelivery(ctx, tx, turn)
	if err != nil {
		return d, err
	}
	if d.ChatID != chat {
		return d, ErrDesignTurnChatMismatch
	}
	if designQueueRepeated(d, version, action) {
		return d, tx.Commit()
	}
	if err = checkDesignQueue(d, version, action); err != nil {
		return d, err
	}
	res, err := tx.ExecContext(ctx, `UPDATE design_turns SET edit_version=edit_version+1 WHERE id=? AND edit_version=? AND delivery=? AND run_id IS NULL AND answer IS NULL AND error=''`, turn, version, d.Delivery)
	if err != nil {
		return d, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return d, err
	}
	if n != 1 {
		return d, ErrDesignQueueChanged
	}
	if err = writeDesignQueue(ctx, tx, d, action, input, run); err != nil {
		return d, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE design_chats SET updated_at=? WHERE id=?`, timestamp(at), chat); err != nil {
		return d, err
	}
	d, err = designDelivery(ctx, tx, turn)
	if err != nil {
		return d, err
	}
	return d, tx.Commit()
}

func writeDesignQueue(ctx context.Context, tx *sql.Tx, d DesignDelivery, action string, input DesignTurnInput, run int64) error {
	delivery := d.Delivery
	switch action {
	case "edit":
		if _, err := tx.ExecContext(ctx, `UPDATE design_turns SET text=?,model=? WHERE id=?`, input.Text, input.Model, d.ID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM design_attachments WHERE turn_id=?`, d.ID); err != nil {
			return err
		}
		if err := insertDesignAttachments(ctx, tx, d.ID, input.Attachments); err != nil {
			return err
		}
	case "cancel":
		delivery = "cancelled"
	case "promote":
		delivery = "ready"
		var active bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM design_turns WHERE chat_id=? AND id<>? AND (delivery='running' OR (run_id IS NOT NULL AND answer IS NULL AND error='')))`, d.ChatID, d.ID).Scan(&active); err != nil {
			return err
		}
		if active {
			delivery = "steer"
		}
	case "claim":
		delivery = "running"
		if err := recordDesignExecution(ctx, tx, d.ID, run); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE design_turns SET run_id=? WHERE id=?`, run, d.ID); err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, `UPDATE design_turns SET delivery=? WHERE id=?`, delivery, d.ID)
	return err
}
