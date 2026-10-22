package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

var (
	ErrDesignNotReady          = errors.New("design draft is not ready for registration")
	ErrDesignAlreadyRegistered = errors.New("design draft revision already registered")
)

// DesignReadyDraft identifies a completed PASS for the current draft revision.
type DesignReadyDraft struct {
	ChatID               int64
	ChatTitle, ID, Title string
	Revision, PassRun    int64
}

// DesignReady reads one snapshot of drafts and their latest review results.
func (s *Store) DesignReady(ctx context.Context) (ready []DesignReadyDraft, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer rollback(tx, &err)
	ready, err = designReady(ctx, tx, "1=1")
	if err != nil {
		return nil, err
	}
	return ready, tx.Commit()
}

func designReady(ctx context.Context, tx *sql.Tx, where string, args ...any) ([]DesignReadyDraft, error) {
	rows, err := tx.QueryContext(ctx, `SELECT c.id,c.title,d.id,d.title,d.revision,COALESCE(t.run_id,0),COALESCE(json_extract(r.result,'$.revision'),0)=d.revision AND COALESCE(json_extract(r.result,'$.review.verdict'),'')='pass' AND t.delivery='done' AND t.error=''
		FROM design_drafts d JOIN design_chats c ON c.id=d.chat_id
		LEFT JOIN design_turns t ON t.id=(SELECT MAX(p.id) FROM design_turns p JOIN runs q ON q.id=p.run_id WHERE p.chat_id=d.chat_id AND p.kind='review' AND q.stage='design_review' AND json_extract(q.result,'$.goal')=d.id)
		LEFT JOIN runs r ON r.id=t.run_id WHERE `+where+` ORDER BY c.id,d.id`, args...)
	if err != nil {
		return nil, err
	}
	var drafts, ready []DesignReadyDraft
	var matches []bool
	for rows.Next() {
		var d DesignReadyDraft
		var match sql.NullBool
		if err := rows.Scan(&d.ChatID, &d.ChatTitle, &d.ID, &d.Title, &d.Revision, &d.PassRun, &match); err != nil {
			return nil, errors.Join(err, rows.Close())
		}
		drafts = append(drafts, d)
		matches = append(matches, match.Valid && match.Bool)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	for i, d := range drafts {
		revision, err := designRegisteredRevision(ctx, tx, d.ChatID, d.ID)
		if err != nil {
			return nil, err
		}
		if matches[i] && revision != d.Revision {
			ready = append(ready, d)
		}
	}
	return ready, nil
}

// RegisterReadyDesign checks readiness again under writer authority and commits
// the Goal and draft link together, without invoking a model.
func (s *Store) RegisterReadyDesign(ctx context.Context, chat int64, goal string, revision int64, at time.Time) (card []byte, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer rollback(tx, &err)
	if _, err = designChatForWrite(ctx, tx, chat); err != nil {
		return nil, err
	}
	var current int64
	var body string
	if err = tx.QueryRowContext(ctx, `SELECT revision,body FROM design_drafts WHERE chat_id=? AND id=?`, chat, goal).Scan(&current, &body); errors.Is(err, sql.ErrNoRows) {
		return nil, ErrDesignNotReady
	}
	if err != nil {
		return nil, err
	}
	if current != revision {
		return nil, ErrDesignDraftChanged
	}
	ready, err := designReady(ctx, tx, `c.id=? AND d.id=?`, chat, goal)
	if err != nil {
		return nil, err
	}
	var registering bool
	if err = tx.QueryRowContext(ctx, `SELECT registering_turn_id IS NOT NULL FROM design_chats WHERE id=?`, chat).Scan(&registering); err != nil {
		return nil, err
	}
	if len(ready) == 0 || registering {
		return nil, ErrDesignNotReady
	}
	if err = registerDesignDraft(ctx, tx, chat, ready[0].PassRun, revision, goal, at); err != nil {
		return nil, err
	}
	// The PASS turn keeps its place and answer; only its display notice changes.
	if _, err = tx.ExecContext(ctx, `UPDATE design_turns SET notice=? WHERE chat_id=? AND kind='review' AND run_id=?`, "Goal "+goal+"를 등록했습니다. [Goal 확인](/projects).", chat, ready[0].PassRun); err != nil {
		return nil, err
	}
	return []byte(body), tx.Commit()
}
