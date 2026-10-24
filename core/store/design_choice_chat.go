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
	res, err := tx.ExecContext(ctx, `INSERT INTO design_turns(chat_id,text,model,created_at,delivery,accepts_choices) SELECT ?,text,?,?, 'ready',accepts_choices FROM design_turns WHERE id=?`, id, model, timestamp(at), origin)
	if err != nil {
		return err
	}
	turn, err := res.LastInsertId()
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO design_attachments(turn_id,name,mime,size,data) SELECT ?,name,mime,size,data FROM design_attachments WHERE turn_id=?`, turn, origin); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE design_turns SET delivery='done',answer=?,answered_at=? WHERE id=?`, fmt.Sprintf(lang.Text(lang.Current(), "새 대화 %d로 옮겼습니다"), id), timestamp(at), answer)
	return err
}
