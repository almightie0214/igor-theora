package engine

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

// Idle chats have no pending input for SaveDesignTurnDraft; seed their saved snapshot.
func seedIdleDesignDraft(t *testing.T, f *fixture, chat int64, id string, body []byte) (draftID string, revision int64, err error) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(f.dir, ".theora", "data", "core.sqlite3")+"?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_txlock=immediate")
	if err != nil {
		return "", 0, err
	}
	defer db.Close()
	tx, err := db.BeginTx(f.ctx, nil)
	if err != nil {
		return "", 0, err
	}
	defer tx.Rollback()
	at := f.clock.Now().UTC().Format(time.RFC3339)
	if id == "" {
		var seq int64
		if err = tx.QueryRowContext(f.ctx, `SELECT COALESCE(MAX(seq),0)+1 FROM design_drafts WHERE chat_id=?`, chat).Scan(&seq); err != nil {
			return "", 0, err
		}
		draftID = graph.DraftID(seq)
		revision = 1
		if _, err = tx.ExecContext(f.ctx, `INSERT INTO design_drafts(chat_id,id,seq,title,revision,body,updated_at) VALUES(?,?,?,COALESCE(json_extract(?4,'$.title'),''),1,?4,?5)`, chat, draftID, seq, string(body), at); err != nil {
			return "", 0, err
		}
	} else {
		draftID = id
		if err = tx.QueryRowContext(f.ctx, `UPDATE design_drafts SET title=COALESCE(json_extract(?1,'$.title'),''),revision=revision+1,body=?1,updated_at=?2 WHERE chat_id=?3 AND id=?4 RETURNING revision`, string(body), at, chat, draftID).Scan(&revision); err != nil {
			return "", 0, err
		}
	}
	if _, err = tx.ExecContext(f.ctx, `UPDATE design_chats SET draft=?,draft_id=?,draft_revision=?,updated_at=? WHERE id=?`, string(body), draftID, revision, at, chat); err != nil {
		return "", 0, err
	}
	return draftID, revision, tx.Commit()
}

// Notices own pending approval selection; events retain the complete card.
func pendingAssistantAsks(f *fixture) ([]store.AssistantAsk, error) {
	notices, err := f.db.DesignNotices(f.ctx)
	if err != nil {
		return nil, err
	}
	var asks []store.AssistantAsk
	for _, notice := range notices {
		var run, seq int64
		if _, err := fmt.Sscanf(notice.Key, "approval:%d:%d", &run, &seq); err != nil {
			continue
		}
		events, err := f.db.Events(f.ctx, run)
		if err != nil {
			return nil, err
		}
		for _, event := range events {
			var note struct {
				Ask *store.AssistantAsk `json:"assistant_ask"`
			}
			if event.Kind != "note" {
				continue
			}
			if err := json.Unmarshal([]byte(event.Payload), &note); err != nil {
				return nil, err
			}
			if note.Ask != nil && note.Ask.Seq == seq {
				note.Ask.RunID = run
				asks = append(asks, *note.Ask)
			}
		}
	}
	return asks, nil
}

func claimDesignTurn(t *testing.T, f *fixture, id, run int64) error {
	t.Helper()
	turn, err := f.db.DesignTurn(f.ctx, id)
	if err != nil {
		return err
	}
	deliveries, err := f.db.DesignDeliveries(f.ctx, turn.ChatID)
	if err != nil {
		return err
	}
	for _, d := range deliveries {
		if d.ID == id {
			_, err := f.db.ClaimDesignQueue(f.ctx, d.ChatID, id, d.EditVersion, run, f.clock.Now())
			return err
		}
	}
	return sql.ErrNoRows
}

func recordFixtureModelTurn(t *testing.T, f *fixture, a *attemptState, plan store.ModelTurn) error {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(f.dir, ".theora", "data", "core.sqlite3")+"?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_txlock=immediate")
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.BeginTx(f.ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := store.RecordModelTurnTx(f.ctx, tx, ref(a.task), plan, f.clock.Now()); err != nil {
		return err
	}
	return tx.Commit()
}
