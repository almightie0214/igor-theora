package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
)

var (
	ErrDesignNotReady          = errors.New("design draft is not ready for registration")
	ErrDesignAlreadyRegistered = errors.New("design draft revision already registered")
)

type DesignReadyDraft struct {
	ChatID               int64
	ChatTitle, ID, Title string
	Revision, PassRun    int64
}

type DesignStalledDraft struct {
	ChatID     int64
	ChatTitle  string
	Revision   int64
	TurnID     int64
	Chains     []string
	AnsweredAt time.Time
}

const designLatestReviewJoinSQL = `LEFT JOIN design_turns t ON t.id=(SELECT MAX(p.id) FROM design_turns p JOIN runs q ON q.id=p.run_id WHERE p.chat_id=d.chat_id AND p.kind='review' AND q.stage='design_review' AND json_extract(q.result,'$.draft')=d.id)
		LEFT JOIN runs r ON r.id=t.run_id`

func (s *Store) DesignReady(ctx context.Context) (ready []DesignReadyDraft, err error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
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

func (s *Store) DesignStalled(ctx context.Context) (stalled []DesignStalledDraft, err error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer rollback(tx, &err)
	stalled, err = designStalled(ctx, tx)
	if err != nil {
		return nil, err
	}
	return stalled, tx.Commit()
}

func designStalled(ctx context.Context, tx *sql.Tx) ([]DesignStalledDraft, error) {
	rows, err := tx.QueryContext(ctx, `SELECT c.id,COALESCE(`+goalRoomTitleSQL+`,c.title),d.revision,t.id,COALESCE(json_extract(r.result,'$.stalled_chains'),''),COALESCE(t.answered_at,'')
		FROM design_drafts d JOIN design_chats c ON c.id=d.chat_id
		LEFT JOIN goals g ON g.id=c.goal_id
		`+designLatestReviewJoinSQL+`
		WHERE t.delivery='done' AND t.error=''
		AND COALESCE(json_extract(r.result,'$.revision'),0)=d.revision
		AND COALESCE(json_extract(r.result,'$.review.verdict'),'')='changes_requested'
		AND COALESCE(json_extract(r.result,'$.stalled'),0)=1
		AND NOT EXISTS (SELECT 1 FROM design_turns u WHERE u.chat_id=d.chat_id AND u.id>t.id AND u.kind IN ('','answer','revise','review') AND u.delivery<>'cancelled')
		ORDER BY c.id,d.seq`)
	if err != nil {
		return nil, err
	}
	var stalled []DesignStalledDraft
	for rows.Next() {
		var d DesignStalledDraft
		var chains, answered string
		if err := rows.Scan(&d.ChatID, &d.ChatTitle, &d.Revision, &d.TurnID, &chains, &answered); err != nil {
			return nil, errors.Join(err, rows.Close())
		}
		if chains != "" {
			if err := json.Unmarshal([]byte(chains), &d.Chains); err != nil {
				return nil, errors.Join(fmt.Errorf("decode stalled chains: %w", err), rows.Close())
			}
		}
		if answered != "" {
			if d.AnsweredAt, err = time.Parse(time.RFC3339, answered); err != nil {
				return nil, errors.Join(err, rows.Close())
			}
		}
		stalled = append(stalled, d)
	}
	return stalled, errors.Join(rows.Err(), rows.Close())
}

func designReady(ctx context.Context, tx *sql.Tx, where string, args ...any) ([]DesignReadyDraft, error) {
	rows, err := tx.QueryContext(ctx, `SELECT c.id,c.title,d.id,d.title,d.revision,COALESCE(t.run_id,0),COALESCE(json_extract(r.result,'$.revision'),0)=d.revision AND COALESCE(json_extract(r.result,'$.review.verdict'),'')='pass' AND t.delivery='done' AND t.error=''
		FROM design_drafts d JOIN design_chats c ON c.id=d.chat_id
		`+designLatestReviewJoinSQL+` WHERE `+where+` ORDER BY c.id,d.seq`, args...)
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

func (s *Store) RegisterReadyDesign(ctx context.Context, chat int64, draft string, revision int64, at time.Time) (goalID string, card []byte, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", nil, err
	}
	defer rollback(tx, &err)
	if _, err = designChatForWrite(ctx, tx, chat); err != nil {
		return "", nil, err
	}
	goalID, card, _, err = registerReadyDesign(ctx, tx, chat, draft, revision, 0, at)
	if err != nil {
		return "", nil, err
	}
	return goalID, card, tx.Commit()
}

// passRun binds a card answer to its source review, not a later PASS.
func registerReadyDesign(ctx context.Context, tx *sql.Tx, chat int64, draft string, revision, passRun int64, at time.Time) (string, []byte, string, error) {
	var current int64
	err := tx.QueryRowContext(ctx, `SELECT revision FROM design_drafts WHERE chat_id=? AND id=?`, chat, draft).Scan(&current)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, "", ErrDesignNotReady
	}
	if err != nil {
		return "", nil, "", err
	}
	if current != revision {
		return "", nil, "", ErrDesignDraftChanged
	}
	ready, err := designReady(ctx, tx, `c.id=? AND d.id=?`, chat, draft)
	if err != nil {
		return "", nil, "", err
	}
	var registering bool
	if err = tx.QueryRowContext(ctx, `SELECT registering_turn_id IS NOT NULL FROM design_chats WHERE id=?`, chat).Scan(&registering); err != nil {
		return "", nil, "", err
	}
	if len(ready) == 0 || registering {
		return "", nil, "", ErrDesignNotReady
	}
	if passRun != 0 && passRun != ready[0].PassRun {
		return "", nil, "", ErrDesignNotReady
	}
	goalID, updatedBody, started, err := registerDesignDraft(ctx, tx, chat, ready[0].PassRun, revision, draft, at)
	if err != nil {
		return "", nil, "", err
	}
	notice := "Goal %s를 등록했습니다. [Goal 확인](/projects)."
	if started {
		notice = "Goal %s를 등록했습니다. 바로 시작합니다. [Goal 확인](/projects)."
	}
	notice = fmt.Sprintf(lang.Text(lang.Current(), notice), goalID)
	if _, err = tx.ExecContext(ctx, `UPDATE design_turns SET notice=? WHERE chat_id=? AND kind='review' AND run_id=?`, notice, chat, ready[0].PassRun); err != nil {
		return "", nil, "", err
	}
	_, err = tx.ExecContext(ctx, `UPDATE design_turns AS q SET choice_closed_at=? WHERE q.chat_id=? AND json_extract(q.decision,'$.kind')='register' AND `+designChoicePending+` AND EXISTS(SELECT 1 FROM runs r WHERE r.id=q.run_id AND r.stage='design_review' AND json_extract(r.result,'$.draft')=?)`, timestamp(at), chat, draft)
	return goalID, updatedBody, notice, err
}
