package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
)

func finishDesignChoice(ctx context.Context, tx *sql.Tx, chat DesignChat, source, answer int64, model string, answers []DesignAnswer, at time.Time) error {
	if _, err := tx.ExecContext(ctx, `UPDATE design_chats SET updated_at=?,queue_paused=0 WHERE id=?`, timestamp(at), chat.ID); err != nil {
		return err
	}
	selected := false
	for _, answer := range answers {
		selected = selected || answer.OptionID == "new-chat"
	}
	if !selected {
		return nil
	}
	// A revise question refers back to the user input that caused the proposal.
	var origin int64
	var text string
	err := tx.QueryRowContext(ctx, `WITH RECURSIVE chain AS (
 SELECT id,kind,text,source_turn_id FROM design_turns WHERE id=? AND chat_id=?
 UNION ALL SELECT t.id,t.kind,t.text,t.source_turn_id FROM design_turns t JOIN chain c ON t.id=c.source_turn_id WHERE t.chat_id=?
 ) SELECT id,text FROM chain WHERE kind IN ('','answer') LIMIT 1`, source, chat.ID, chat.ID).Scan(&origin, &text)
	if err != nil {
		return err
	}
	id, err := createDesignChat(ctx, tx, text, at)
	if err != nil {
		return err
	}
	folders, err := json.Marshal(chat.Folders)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE design_chats SET mode=?,folders=?,model=? WHERE id=?`, chat.Mode, string(folders), model, id); err != nil {
		return err
	}
	if err := copyDesignChoiceTurns(ctx, tx, id, origin, source, answer, model, at); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE design_turns SET delivery='done',answer=?,answered_at=? WHERE id=?`, fmt.Sprintf(lang.Text(lang.Current(), "새 대화 %d로 옮겼습니다"), id), timestamp(at), answer)
	return err
}

func copyDesignChoiceTurns(ctx context.Context, tx *sql.Tx, chat, origin, source, answer int64, model string, at time.Time) error {
	res, err := tx.ExecContext(ctx, `INSERT INTO design_turns(chat_id,text,answer,decision,model,created_at,answered_at,delivery,accepts_choices)
 SELECT ?,o.text,s.answer,s.decision,?,?,?,'done',o.accepts_choices FROM design_turns o JOIN design_turns s ON s.id=? WHERE o.id=?`, chat, model, timestamp(at), timestamp(at), source, origin)
	if err != nil {
		return err
	}
	first, err := res.LastInsertId()
	if err != nil {
		return err
	}
	res, err = tx.ExecContext(ctx, `INSERT INTO design_turns(chat_id,kind,source_turn_id,text,answers,model,created_at,delivery,accepts_choices)
 SELECT ?,'answer',?,text,answers,?,?,'ready',accepts_choices FROM design_turns WHERE id=?`, chat, first, model, timestamp(at), answer)
	if err != nil {
		return err
	}
	second, err := res.LastInsertId()
	if err != nil {
		return err
	}
	for _, pair := range [][2]int64{{origin, first}, {answer, second}} {
		if _, err := tx.ExecContext(ctx, `INSERT INTO design_attachments(turn_id,name,mime,size,data) SELECT ?,name,mime,size,data FROM design_attachments WHERE turn_id=? ORDER BY id`, pair[1], pair[0]); err != nil {
			return err
		}
	}
	return nil
}
