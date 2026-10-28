package store

import (
	"context"
	"database/sql"
	_ "embed"
	"testing"
)

// Frozen installation boundary from 5651281c6438a5d76bf0f13c319be3738b138049:
// chat_marks.go ensureNoticeSchema and store.go applyOpenSchema. The remaining
// Open additions do not install notice objects; ordinary writes use Store APIs.
//
//go:embed notice_open_schema_test.sql
var noticePreparedBase string

const noticeSchema = `CREATE TABLE IF NOT EXISTS telegram_messages (
  key TEXT PRIMARY KEY, chat_id INTEGER NOT NULL, message_id INTEGER NOT NULL,
  goal_id TEXT, task_id TEXT, sent_at TEXT NOT NULL);
CREATE VIEW IF NOT EXISTS chat_marks AS
WITH parts AS (
  SELECT key, goal_id, task_id, sent_at,
    '[' || replace(json_quote(key), ':', '","') || ']' AS tokens
  FROM telegram_messages WHERE chat_id=0 AND message_id=0
), fields AS (
  SELECT *, json_array_length(tokens) AS n, json_extract(tokens,'$[0]') AS kind,
    json_extract(tokens,'$[1]') AS a, json_extract(tokens,'$[2]') AS b,
    json_extract(tokens,'$[3]') AS c, json_extract(tokens,'$[4]') AS d
  FROM parts
)
SELECT key, goal_id, task_id, sent_at AS at FROM fields WHERE
  (kind IN ('handover-chat','handover-told') AND n=2 AND CAST(CAST(a AS INTEGER) AS TEXT)=a AND CAST(a AS INTEGER)>0)
  OR (kind IN ('newchat','delivery') AND n=3 AND CAST(CAST(a AS INTEGER) AS TEXT)=a AND CAST(a AS INTEGER)>0 AND CAST(CAST(b AS INTEGER) AS TEXT)=b AND CAST(b AS INTEGER)>0)
  OR (kind='forward' AND n=5 AND a<>'' AND d<>'' AND CAST(CAST(b AS INTEGER) AS TEXT)=b AND CAST(b AS INTEGER)>0 AND CAST(CAST(c AS INTEGER) AS TEXT)=c AND CAST(c AS INTEGER)>0)
  OR (kind='handover' AND n=3 AND instr(a,'/')>1 AND instr(a,'/')<length(a) AND instr(substr(a,instr(a,'/')+1),'/')=0 AND CAST(CAST(b AS INTEGER) AS TEXT)=b AND CAST(b AS INTEGER)>0);
CREATE TRIGGER IF NOT EXISTS chat_marks_insert INSTEAD OF INSERT ON chat_marks BEGIN
  INSERT INTO telegram_messages(key,chat_id,message_id,goal_id,task_id,sent_at)
    VALUES(NEW.key,0,0,NEW.goal_id,NEW.task_id,NEW.at);
  SELECT CASE WHEN NOT EXISTS(SELECT 1 FROM chat_marks WHERE key=NEW.key)
    THEN RAISE(ABORT,'invalid chat mark') END;
END;
CREATE TABLE IF NOT EXISTS briefings (
  id INTEGER PRIMARY KEY AUTOINCREMENT, chat_id INTEGER NOT NULL, message_id INTEGER NOT NULL,
  text TEXT NOT NULL, created_at TEXT NOT NULL, run_id INTEGER, answer TEXT,
  answered_at TEXT, sent_at TEXT, error TEXT NOT NULL DEFAULT '', UNIQUE (chat_id, message_id));`

func noticePreparedSchema(ctx context.Context, tx *sql.Tx) error {
	var finalTable, oldView bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='chat_marks')`).Scan(&finalTable); err != nil {
		return err
	}
	if finalTable {
		return nil
	}
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='view' AND name='chat_marks' AND instr(sql,?)=0)`, "kind IN ('newchat','delivery')").Scan(&oldView); err != nil {
		return err
	}
	if oldView {
		if _, err := tx.ExecContext(ctx, `DROP TRIGGER IF EXISTS chat_marks_insert; DROP VIEW chat_marks`); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, noticeSchema); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, noticeBriefRows)
	return err
}

func noticePastBrief(t *testing.T, s *Store) {
	_, err := s.db.Exec(noticeBriefRows)
	designError(t, err, nil)
}

const noticeBriefRows = `INSERT INTO goals(id,title,spec,created_at) VALUES('theora-briefer','Telegram briefings','Reserved for brief runs','2026-01-01T00:00:00Z') ON CONFLICT(id) DO NOTHING;
 INSERT INTO tasks(goal_id,id,title,spec,status,blocked_reason,created_at,updated_at) VALUES('theora-briefer','briefer','Telegram briefings','Reserved for brief runs','blocked','closed: reserved for brief runs','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z') ON CONFLICT(goal_id,id) DO NOTHING`

func noticePreparedOpen(t *testing.T, path string) *Store {
	db := writerWaitDB(t, path)
	designError(t, noticePreparedApply(db), nil)
	return &Store{db: db}
}

func noticePreparedApply(db *sql.DB) (err error) {
	ctx := context.Background()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	// The prepared schema has no physical chat_marks TABLE definition.
	if _, err = tx.ExecContext(ctx, noticePreparedBase); err != nil {
		return err
	}
	if err = noticePreparedSchema(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}
