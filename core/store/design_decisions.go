package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

var ErrDesignProposalAbsent = errors.New("latest design turn has no eligible proposal")

// DraftAction requests review or registration of a saved draft.
type DraftAction struct {
	Action   string `json:"action"`
	Revision int64  `json:"revision"`
	Goal     string `json:"goal"`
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
	if (a.Action != "review" && a.Action != "register") || a.Revision <= 0 || strings.TrimSpace(a.Goal) == "" {
		return nil
	}
	return a
}

// A decision's answer may request review, but never grants registration authority.
func (t *DesignTurn) readDraftAction(result string) {
	if len(t.Decision) != 0 {
		return
	}
	a := designDraftAction(result)
	if t.Kind == "answer" && (a == nil || a.Action != "review") {
		return
	}
	t.DraftAction = a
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
