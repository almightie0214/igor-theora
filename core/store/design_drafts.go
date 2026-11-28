package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

var ErrDesignDraftNotFound = errors.New("design draft not found")

// The Goal link is per draft so several drafts stay independent.
type DesignDraft struct {
	ID, Title, GoalID  string
	Seq                int64
	Revision           int64
	RegisteredRun      int64
	RegisteredRevision int64
	Body               []byte
}

func putDesignDraft(ctx context.Context, tx *sql.Tx, chat int64, id string, body []byte, at time.Time) (draftID string, revision int64, err error) {
	if id == "" {
		var seq int64
		if err = tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq),0)+1 FROM design_drafts WHERE chat_id=?`, chat).Scan(&seq); err != nil {
			return "", 0, err
		}
		draftID = graph.DraftID(seq)
		err = tx.QueryRowContext(ctx, `INSERT INTO design_drafts(chat_id,id,seq,title,revision,body,updated_at)
			VALUES(?1,?2,?3,COALESCE(json_extract(CASE WHEN json_valid(?4) THEN ?4 END,'$.title'),''),1,?4,?5)
			RETURNING revision`, chat, draftID, seq, string(body), timestamp(at)).Scan(&revision)
		if err != nil {
			return "", 0, err
		}
		return draftID, revision, nil
	}
	if _, ok := graph.ParseDraftID(id); !ok {
		return "", 0, fmt.Errorf("invalid draft id %q: expected D-<n>", id)
	}
	err = tx.QueryRowContext(ctx, `UPDATE design_drafts
		SET title=COALESCE(json_extract(CASE WHEN json_valid(?3) THEN ?3 END,'$.title'),''),
			revision=revision+1,body=?3,updated_at=?4
		WHERE chat_id=?1 AND id=?2 RETURNING revision`, chat, id, string(body), timestamp(at)).Scan(&revision)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, fmt.Errorf("%w: %s", ErrDesignDraftNotFound, id)
	}
	if err != nil {
		return "", 0, err
	}
	return id, revision, nil
}

func (s *Store) DesignDrafts(ctx context.Context, chat int64) (drafts []DesignDraft, err error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer rollback(tx, &err)
	rows, err := tx.QueryContext(ctx, `SELECT id,seq,title,revision,body,COALESCE(goal_id,''),COALESCE(registered_run,0) FROM design_drafts WHERE chat_id=? ORDER BY seq`, chat)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var draft DesignDraft
		var body string
		if err := rows.Scan(&draft.ID, &draft.Seq, &draft.Title, &draft.Revision, &body, &draft.GoalID, &draft.RegisteredRun); err != nil {
			return nil, err
		}
		draft.Body = []byte(body)
		drafts = append(drafts, draft)
	}
	if err = errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	for i := range drafts {
		drafts[i].RegisteredRevision, err = designRegisteredRevision(ctx, tx, chat, drafts[i].ID)
		if err != nil {
			return nil, err
		}
	}
	return drafts, tx.Commit()
}

// Goals, runs and events stay as execution evidence; run cleanup must finish before deleting its chat.
func (s *Store) DeleteDesignChat(ctx context.Context, id int64) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	chat, err := designChatForWrite(ctx, tx, id)
	if err != nil {
		return err
	}
	if chat.GoalRoomUnfinished {
		return ErrGoalRoomUnfinished
	}
	if chat.Running {
		return ErrDesignChatRunning
	}
	for _, statement := range []string{
		`DELETE FROM design_attachments WHERE turn_id IN (SELECT id FROM design_turns WHERE chat_id=?)`,
		`DELETE FROM design_turns WHERE chat_id=?`,
		`DELETE FROM design_drafts WHERE chat_id=?`,
		`DELETE FROM design_chats WHERE id=?`,
	} {
		if _, err = tx.ExecContext(ctx, statement, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}
