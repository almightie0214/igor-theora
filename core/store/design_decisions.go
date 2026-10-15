package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrDesignProposalAbsent = errors.New("latest design turn has no eligible proposal")
	ErrDesignConfirmation   = errors.New("design confirmation does not match proposal")
)

// DraftAction requests a registration review or proposes a confirmed deletion.
type DraftAction struct {
	Action   string `json:"action"`
	Revision int64  `json:"revision"`
	Goal     string `json:"goal"`
}

// DesignDecision holds a consumed deletion confirmation, already completed.
type DesignDecision struct {
	TurnID int64
	DraftAction
}

const designDecisionProcessing = "Goal 등록을 처리하고 있습니다."
const designDecisionUnknown = "등록 결과를 확인하지 못했습니다. Goal 목록을 확인하고 필요하면 새 제안을 요청하세요. 자동으로 다시 등록하지 않습니다."

func designDraftAction(result string) *DraftAction {
	var value struct {
		DraftAction *DraftAction `json:"draft_action"`
	}
	if json.Unmarshal([]byte(result), &value) != nil || value.DraftAction == nil {
		return nil
	}
	a := value.DraftAction
	if (a.Action != "register" && a.Action != "delete") || a.Revision <= 0 || strings.TrimSpace(a.Goal) == "" {
		return nil
	}
	return a
}

func designConfirmation(a DraftAction) string {
	if a.Action == "register" {
		return fmt.Sprintf("등록 %s r%d", a.Goal, a.Revision)
	}
	return fmt.Sprintf("초안삭제 r%d", a.Revision)
}

// BeginDesignDecision serializes admission with all other chat writes. Refusal
// rolls back even the lock write, leaving no confirmation turn behind.
func (s *Store) BeginDesignDecision(ctx context.Context, chat int64, input DesignTurnInput, at time.Time) (decision DesignDecision, err error) {
	if len(input.Attachments) != 0 {
		return decision, &DesignAttachmentError{Reason: "confirmation cannot have attachments"}
	}
	hash, err := designRequestHash(chat, input)
	if err != nil {
		return decision, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return decision, err
	}
	defer rollback(tx, &err)
	// Serialize with every admission writer before checking the original intent.
	if _, err = tx.ExecContext(ctx, `UPDATE design_chats SET id=id WHERE id=?`, chat); err != nil {
		return decision, err
	}
	if input.RequestID != "" {
		prior, priorErr := designRequestTurn(ctx, tx, input.RequestID, hash)
		if priorErr == nil {
			decision.TurnID = prior.ID
			return decision, tx.Commit()
		}
		if !errors.Is(priorErr, sql.ErrNoRows) {
			return decision, priorErr
		}
	}
	c, err := designChatForWrite(ctx, tx, chat)
	if err != nil {
		return decision, err
	}
	a, err := designDecisionAction(ctx, tx, c, input.Text)
	if err != nil {
		return decision, err
	}
	if a.Action != "delete" {
		return decision, ErrDesignProposalAbsent
	}
	answer := fmt.Sprintf("초안 %s r%d를 삭제했습니다. 대화와 첨부는 유지됩니다.", a.Goal, a.Revision)
	_, err = tx.ExecContext(ctx, `UPDATE design_chats SET draft='',draft_revision=draft_revision+1,updated_at=? WHERE id=?`, timestamp(at), chat)
	if err != nil {
		return decision, err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO design_turns(chat_id,text,created_at,answer,answered_at,delivery,request_id,request_hash,accepts_choices) VALUES(?,?,?,?,?,'done',?,?,?)`, chat, input.Text, timestamp(at), answer, timestamp(at), input.RequestID, hash, input.AcceptsChoices)
	if err != nil {
		return decision, err
	}
	decision.TurnID, err = res.LastInsertId()
	if err != nil {
		return decision, err
	}
	decision.DraftAction = a
	return decision, tx.Commit()
}

func designDecisionAction(ctx context.Context, tx *sql.Tx, c DesignChat, text string) (DraftAction, error) {
	if c.Pending {
		return DraftAction{}, ErrDesignTurnPending
	}
	turns, err := designTurns(ctx, tx, `t.chat_id=? ORDER BY t.id DESC LIMIT 1`, c.ID)
	if err != nil {
		return DraftAction{}, err
	}
	if len(turns) == 0 || turns[0].DraftAction == nil {
		return DraftAction{}, ErrDesignProposalAbsent
	}
	a := *turns[0].DraftAction
	if len(c.Draft) == 0 || c.Revision != a.Revision || c.DraftID != a.Goal {
		return a, ErrDesignDraftChanged
	}
	if strings.TrimSpace(text) != designConfirmation(a) {
		return a, ErrDesignConfirmation
	}
	return a, nil
}

// FinishDesignDecision completes historical UI processing answers atomically.
// New confirmations only delete drafts and never create a processing answer.
// The caller supplies the success link/warning or failure reason; an empty goalID
// denotes failure. A consumed decision is never
// executed again, including after a failed registration.
func (s *Store) FinishDesignDecision(ctx context.Context, chat, turn int64, goalID, answer string, at time.Time) (err error) {
	if strings.TrimSpace(answer) == "" || answer == designDecisionProcessing {
		return errors.New("design decision requires a final answer")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	res, err := tx.ExecContext(ctx, `UPDATE design_turns SET answer=?,answered_at=? WHERE id=? AND chat_id=? AND run_id IS NULL AND answer=? AND error='' AND EXISTS(SELECT 1 FROM design_chats c WHERE c.id=? AND c.registering_revision IS NOT NULL AND c.goal_id IS NULL)`, answer, timestamp(at), turn, chat, designDecisionProcessing, chat)
	if err = affected(res, err, "finish design decision"); err != nil {
		return err
	}
	if goalID == "" {
		_, err = tx.ExecContext(ctx, `UPDATE design_chats SET registering_revision=NULL,updated_at=? WHERE id=?`, timestamp(at), chat)
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE design_chats SET goal_id=?,registered_at=?,registering_revision=NULL,updated_at=? WHERE id=?`, goalID, timestamp(at), timestamp(at), chat)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

// Clean up markers and processing answers left by old UI registrations in one
// transaction, so interruption cannot expose an executable turn.
func cancelDesignRegistration(ctx context.Context, tx *sql.Tx, chat int64) error {
	if _, err := tx.ExecContext(ctx, `UPDATE design_chats SET registering_revision=NULL WHERE id=?`, chat); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE design_turns SET answer=? WHERE chat_id=? AND run_id IS NULL AND answer=? AND error=''`, designDecisionUnknown, chat, designDecisionProcessing)
	return err
}
