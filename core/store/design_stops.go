package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

const DesignTurnStopped = "사용자가 생성을 정지했습니다."

var (
	ErrDesignTurnNotPending   = errors.New("design turn is not pending")
	ErrDesignTurnChatMismatch = errors.New("design turn belongs to another chat")
)

// StopDesignTurn records intent, not completion of the provider cancellation.
func (s *Store) StopDesignTurn(ctx context.Context, chat, turn int64, at time.Time) (err error) {
	if chat <= 0 || turn <= 0 {
		return errors.New("stop design turn requires positive chat and turn")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	if _, err = designChatForWrite(ctx, tx, chat); err != nil {
		return err
	}
	if err = pendingDesignTurnForWrite(ctx, tx, chat, turn); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE design_turns SET delivery='done',error=?,answered_at=? WHERE id=? AND answer IS NULL AND error=''`, DesignTurnStopped, timestamp(at), turn)
	if err = affected(res, err, "stop design turn"); err != nil {
		return err
	}
	if err = pauseDesignQueue(ctx, tx, chat); err != nil {
		return err
	}
	return tx.Commit()
}

// PauseDesignQueue keeps accepted inputs after a failed run. The current input's
// provider retry/reset contract is unchanged; only waiting inputs are paused.
func (s *Store) PauseDesignQueue(ctx context.Context, chat int64) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	if err = pauseDesignQueue(ctx, tx, chat); err != nil {
		return err
	}
	return tx.Commit()
}

func pauseDesignQueue(ctx context.Context, tx *sql.Tx, chat int64) error {
	if _, err := tx.ExecContext(ctx, `UPDATE design_chats SET queue_paused=1 WHERE id=?`, chat); err != nil {
		return err
	}
	// An unconsumed interruption becomes a waiting input, never a silent retry.
	_, err := tx.ExecContext(ctx, `UPDATE design_turns SET delivery='queued',edit_version=edit_version+1 WHERE chat_id=? AND delivery='steer' AND run_id IS NULL AND answer IS NULL AND error=''`, chat)
	return err
}

// The caller holds the SQLite write lock acquired by designChatForWrite.
func pendingDesignTurnForWrite(ctx context.Context, tx *sql.Tx, chat, turn int64) error {
	var owner int64
	var pending bool
	if err := tx.QueryRowContext(ctx, `SELECT chat_id,answer IS NULL AND error='' FROM design_turns WHERE id=?`, turn).Scan(&owner, &pending); err != nil {
		return err
	}
	if owner != chat {
		return ErrDesignTurnChatMismatch
	}
	if !pending {
		return ErrDesignTurnNotPending
	}
	return nil
}

func (s *Store) SaveDesignTurnDraft(ctx context.Context, chat, turn int64, card []byte, at time.Time) (int64, error) {
	if chat <= 0 || turn <= 0 {
		return 0, errors.New("save design turn draft requires positive chat and turn")
	}
	return s.saveDesignDraft(ctx, chat, turn, card, at)
}

// FinishStoppedDesignTurn keeps the stop display and the run linked at start.
// Empty or invalid measurements must not erase an earlier observation.
func (s *Store) FinishStoppedDesignTurn(ctx context.Context, turn, runID int64, meta DesignTurnMeta) error {
	provider, model, ok := strings.Cut(meta.AnsweredModel, "/")
	valid := ok && provider != "" && model != "" && meta.ContextUsed >= 0 && meta.ContextWindow >= 0
	res, err := s.db.ExecContext(ctx, `UPDATE design_turns SET run_id=COALESCE(run_id,?),
 answered_model=CASE WHEN ? THEN ? ELSE answered_model END,
 context_used=CASE WHEN ? THEN ? ELSE context_used END,
 context_window=CASE WHEN ? THEN ? ELSE context_window END
 WHERE id=? AND answer IS NULL AND error=?`, runID, valid, meta.AnsweredModel, valid, meta.ContextUsed, valid, meta.ContextWindow, turn, DesignTurnStopped)
	return affected(res, err, "finish stopped design turn")
}
