package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// DesignDraft is one draft of a chat. The body is the design Markdown and Goal
// card, and the Goal link is per draft so several drafts stay independent.
type DesignDraft struct {
	ID, Title, GoalID  string
	Revision           int64
	RegisteredRun      int64
	RegisteredRevision int64
	Body               []byte
}

// PutDesignDraft upserts one draft of a chat and returns its new revision. A
// known draft only gains a revision, so a saved Goal link and body replacement
// never restarts the revision count.
func (s *Store) PutDesignDraft(ctx context.Context, chat int64, id string, body []byte, at time.Time) (revision int64, err error) {
	if strings.TrimSpace(id) == "" {
		return 0, errors.New("design draft requires an id")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer rollback(tx, &err)
	if _, err = designChatForWrite(ctx, tx, chat); err != nil {
		return 0, err
	}
	revision, err = putDesignDraft(ctx, tx, chat, id, body, at)
	if err != nil {
		return 0, err
	}
	return revision, tx.Commit()
}

func putDesignDraft(ctx context.Context, tx *sql.Tx, chat int64, id string, body []byte, at time.Time) (revision int64, err error) {
	err = tx.QueryRowContext(ctx, `INSERT INTO design_drafts(chat_id,id,title,revision,body,updated_at)
		VALUES(?1,?2,COALESCE(json_extract(CASE WHEN json_valid(?3) THEN ?3 END,'$.title'),''),1,?3,?4)
		ON CONFLICT(chat_id,id) DO UPDATE SET title=excluded.title,revision=design_drafts.revision+1,body=excluded.body,updated_at=excluded.updated_at
		RETURNING revision`, chat, id, string(body), timestamp(at)).Scan(&revision)
	if err != nil {
		return 0, err
	}
	return revision, nil
}

// DesignDrafts returns every draft of the chat in id order.
func (s *Store) DesignDrafts(ctx context.Context, chat int64) (drafts []DesignDraft, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer rollback(tx, &err)
	rows, err := tx.QueryContext(ctx, `SELECT id,title,revision,body,COALESCE(goal_id,''),COALESCE(registered_run,0) FROM design_drafts WHERE chat_id=? ORDER BY id`, chat)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var draft DesignDraft
		var body string
		if err := rows.Scan(&draft.ID, &draft.Title, &draft.Revision, &body, &draft.GoalID, &draft.RegisteredRun); err != nil {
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

// DeleteDesignChat removes a chat's attachments, turns, drafts and the chat row
// in one transaction. Goals, runs and events stay as execution evidence, so an
// unfinished turn that already owns a run refuses the delete instead of losing
// its outcome.
func (s *Store) DeleteDesignChat(ctx context.Context, id int64) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	if _, err = designChatForWrite(ctx, tx, id); err != nil {
		return err
	}
	var running bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM design_turns WHERE chat_id=? AND run_id IS NOT NULL AND answer IS NULL AND error='')`, id).Scan(&running); err != nil {
		return err
	}
	if running {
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
