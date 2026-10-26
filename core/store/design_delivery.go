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

	"github.com/almightie0214/igor-theora/core/lang"
)

var (
	ErrDesignRequestChanged = errors.New("design request id has different initial intent")
	ErrDesignQueueChanged   = errors.New("design queue version or unexecuted state changed")
)

var ErrDesignSteered = errors.New("design turn superseded by accepted steering")

const DesignSteeredText = "추가 지시를 반영해 이어서 진행합니다."
const designSteeredResult = `{"action":"steered","text":"추가 지시를 반영해 이어서 진행합니다."}`
const designWaitingInput = `s.kind IN ('','answer') AND s.delivery IN ('ready','queued','steer','running') AND s.answer IS NULL AND s.error=''`
const designSteerQuery = `SELECT EXISTS(SELECT 1 FROM design_turns t JOIN design_turns s ON s.chat_id=t.chat_id AND s.id<>t.id WHERE t.id=? AND t.run_id IS NOT NULL AND s.run_id IS NULL AND s.answer IS NULL AND s.error='' AND (s.delivery='steer' OR (t.kind='review' AND ` + designWaitingInput + `)))`

func designReplySteered(ctx context.Context, tx *sql.Tx, turn int64, next *DesignTurnNext) (bool, error) {
	steer, err := designSteerPending(ctx, tx, turn)
	if err != nil || steer || next == nil || next.Kind != "review" {
		return steer, err
	}
	return designInputWaiting(ctx, tx, turn)
}

func designInputWaiting(ctx context.Context, tx *sql.Tx, turn int64) (bool, error) {
	var pending bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM design_turns t JOIN design_turns s ON s.chat_id=t.chat_id AND s.id<>t.id WHERE t.id=? AND `+designWaitingInput+`)`, turn).Scan(&pending)
	return pending, err
}

// Advisory; terminal and draft writes repeat it under writer authority, and it never exposes the new instruction.
func (s *Store) DesignSteerPending(ctx context.Context, turn int64) (bool, error) {
	var pending bool
	err := s.db.QueryRowContext(ctx, designSteerQuery, turn).Scan(&pending)
	return pending, err
}

func designSteerPending(ctx context.Context, tx *sql.Tx, turn int64) (bool, error) {
	var pending bool
	err := tx.QueryRowContext(ctx, designSteerQuery, turn).Scan(&pending)
	return pending, err
}

// Caller holds the writer lock; the notice and result marker are one boundary so restart cannot treat a superseded proposal as a reply.
func finishDesignSteered(ctx context.Context, tx *sql.Tx, turn, run int64, meta DesignTurnMeta, at time.Time) error {
	text := lang.Text(lang.Current(), DesignSteeredText)
	res, err := tx.ExecContext(ctx, `UPDATE design_turns SET delivery='steered',answer='',notice=?,answered_at=?,run_id=?,answered_model=?,context_used=?,context_window=?,decision=NULL WHERE id=? AND answer IS NULL AND error='' AND (run_id IS NULL OR run_id=?)`, text, timestamp(at), run, meta.AnsweredModel, meta.ContextUsed, meta.ContextWindow, turn, run)
	if err = affected(res, err, "finish steered design turn"); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE runs SET result=json_set(?, '$.text', ?) WHERE id=? AND status='running' AND stage IN ('design','design_review')`, designSteeredResult, text, run)
	return err
}

type DesignDelivery struct {
	DesignTurn
	Delivery, RequestID          string
	EditVersion                  int64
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
	return d.RunID == 0 && d.AnsweredAt.IsZero() && !d.Complete()
}

func designQueueRepeated(d DesignDelivery, version int64, action string) bool {
	if d.EditVersion <= 0 || d.EditVersion-1 != version || !designQueueUnexecuted(d) {
		return false
	}
	return (action == "cancel" && d.Delivery == "cancelled") || (action == "hold" && d.Delivery == "queued") || (action == "promote" && (d.Delivery == "ready" || d.Delivery == "steer"))
}

func checkDesignQueue(d DesignDelivery, version int64, action string) error {
	if d.EditVersion != version || !designQueueUnexecuted(d) {
		return ErrDesignQueueChanged
	}
	if d.Delivery == "queued" && action != "hold" {
		return nil
	}
	if d.Delivery == "steer" && (action == "hold" || action == "edit" || action == "cancel" || action == "claim") {
		return nil
	}
	if action == "claim" && d.Delivery == "ready" {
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

// Does not change the chat-history DTO used by existing clients and old-format initialization.
func (s *Store) DesignDeliveries(ctx context.Context, chat int64) (deliveries []DesignDelivery, err error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer rollback(tx, &err)
	deliveries, err = designDeliveries(ctx, tx, chat)
	if err != nil {
		return nil, err
	}
	return deliveries, tx.Commit()
}

func designDeliveries(ctx context.Context, tx *sql.Tx, chat int64) ([]DesignDelivery, error) {
	turns, err := designTurns(ctx, tx, `t.chat_id=? ORDER BY t.id`, chat)
	if err != nil {
		return nil, err
	}
	var deliveries []DesignDelivery
	for _, turn := range turns {
		d := DesignDelivery{DesignTurn: turn}
		if err = tx.QueryRowContext(ctx, `SELECT delivery,request_id,edit_version,accepts_choices,previous_turn_id,source_turn_id FROM design_turns WHERE id=?`, turn.ID).Scan(&d.Delivery, &d.RequestID, &d.EditVersion, &d.AcceptsChoices, &d.PreviousTurnID, &d.SourceTurnID); err != nil {
			return nil, err
		}
		deliveries = append(deliveries, d)
	}
	return deliveries, nil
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

func (s *Store) HoldDesignQueue(ctx context.Context, chat, turn, version int64, at time.Time) (DesignDelivery, error) {
	return s.changeDesignQueue(ctx, chat, turn, version, "hold", DesignTurnInput{}, 0, at)
}

// Candidate selection is advisory. The writer repeats this query at claim time.
// A linked open run owns the chat through cleanup, even after publishing its reply.
// An unfinished run link retains its execution slot when Open changes running to ready.
const designDispatchCandidate = `SELECT p.id FROM design_turns p JOIN design_chats c ON c.id=p.chat_id
 WHERE p.chat_id=t.chat_id AND p.answer IS NULL AND p.error='' AND p.delivery IN ('ready','queued','steer','running')
 AND (c.queue_paused=0 OR p.run_id IS NOT NULL)
 AND NOT EXISTS(SELECT 1 FROM design_turns q WHERE q.chat_id=c.id AND ` + designChoicePending + `)
 ORDER BY CASE WHEN p.run_id IS NOT NULL THEN -1 WHEN p.kind='answer' THEN 0 WHEN p.delivery='steer' THEN 1
 WHEN p.kind IN ('review','revise') THEN 4 WHEN p.delivery='queued' THEN 3 ELSE 2 END,p.id LIMIT 1`

func claimDesignQueue(ctx context.Context, tx *sql.Tx, d DesignDelivery, version, run int64, at time.Time) (DesignDelivery, error) {
	var active bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM design_turns a JOIN runs r ON r.id=a.run_id WHERE a.chat_id=? AND r.status='running')`, d.ChatID).Scan(&active); err != nil {
		return d, err
	}
	if active {
		return d, ErrDesignQueueChanged
	}
	var candidate sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT (`+designDispatchCandidate+`) FROM design_turns t WHERE t.id=?`, d.ID).Scan(&candidate); err != nil {
		return d, err
	}
	if !candidate.Valid || candidate.Int64 != d.ID || d.EditVersion != version {
		return d, ErrDesignQueueChanged
	}
	var valid bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM runs WHERE id=? AND goal_id=? AND task_id=? AND status='running' AND stage=?)`, run, DesignGoal, DesignTask, designRunStage(d.Kind)).Scan(&valid); err != nil {
		return d, err
	}
	if !valid {
		return d, errors.New("design claim requires an open matching run")
	}
	if err := writeDesignClaim(ctx, tx, d, at); err != nil {
		return d, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE design_turns SET delivery='running',run_id=?,edit_version=edit_version+1 WHERE id=?`, run, d.ID); err != nil {
		return d, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE design_chats SET updated_at=? WHERE id=?`, timestamp(at), d.ChatID); err != nil {
		return d, err
	}
	d, err := designDelivery(ctx, tx, d.ID)
	if err != nil {
		return d, err
	}
	return d, tx.Commit()
}

func writeDesignClaim(ctx context.Context, tx *sql.Tx, d DesignDelivery, at time.Time) error {
	if _, err := tx.ExecContext(ctx, `UPDATE design_turns SET previous_turn_id=(SELECT last_design_turn_id FROM design_chats WHERE id=?) WHERE id=? AND run_id IS NULL`, d.ChatID, d.ID); err != nil {
		return err
	}
	// New user input retires automatic work, never reviving it after the queue.
	if d.Kind == "" || d.Kind == "answer" {
		if _, err := tx.ExecContext(ctx, `UPDATE design_turns SET delivery='steered',answer='',notice=?,answered_at=? WHERE chat_id=? AND kind IN ('review','revise') AND answer IS NULL AND error=''`, lang.Text(lang.Current(), DesignSteeredText), timestamp(at), d.ChatID); err != nil {
			return err
		}
	}
	if d.Kind != "review" {
		_, err := tx.ExecContext(ctx, `UPDATE design_chats SET last_design_turn_id=? WHERE id=?`, d.ID, d.ChatID)
		return err
	}
	return nil
}

func designRunStage(kind string) string {
	if kind == "review" {
		return "design_review"
	}
	return "design"
}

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
	if err = designQueueForWrite(ctx, tx, chat, action); err != nil {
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
	if action == "claim" {
		return claimDesignQueue(ctx, tx, d, version, run, at)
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
	if err = writeDesignQueue(ctx, tx, d, action, input); err != nil {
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

func writeDesignQueue(ctx context.Context, tx *sql.Tx, d DesignDelivery, action string, input DesignTurnInput) error {
	delivery := d.Delivery
	switch action {
	case "edit":
		c, err := designChatForWrite(ctx, tx, d.ChatID)
		if err != nil {
			return err
		}
		input.Model, err = designInputSnapshot(ctx, tx, c, input)
		if err != nil {
			return err
		}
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
	case "hold":
		delivery = "queued"
	case "promote":
		if _, err := tx.ExecContext(ctx, `UPDATE design_chats SET queue_paused=0 WHERE id=?`, d.ChatID); err != nil {
			return err
		}
		delivery = "ready"
		var active bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM design_turns WHERE chat_id=? AND id<>? AND answer IS NULL AND error='' AND (delivery='running' OR run_id IS NOT NULL))`, d.ChatID, d.ID).Scan(&active); err != nil {
			return err
		}
		if active {
			delivery = "steer"
		}
	}
	_, err := tx.ExecContext(ctx, `UPDATE design_turns SET delivery=? WHERE id=?`, delivery, d.ID)
	return err
}
