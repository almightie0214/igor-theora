package store

import (
	"context"
	"database/sql"
)

// Both direct transfer and plain INSERT validate the same facts, including
// target provenance; request text and deletion marks cannot establish it.
const chatMarkSelect = `WITH parts AS (
 SELECT *, '[' || replace(json_quote(key), ':', '","') || ']' AS tokens FROM source
), fields AS (
 SELECT *, json_array_length(tokens) AS n, json_extract(tokens,'$[0]') AS kind,
 json_extract(tokens,'$[1]') AS a, json_extract(tokens,'$[2]') AS b,
 json_extract(tokens,'$[3]') AS c, json_extract(tokens,'$[4]') AS d FROM parts
)
SELECT key,goal_id,task_id,at FROM fields WHERE
 (kind IN ('handover-chat','handover-told') AND n=2 AND CAST(CAST(a AS INTEGER) AS TEXT)=a AND CAST(a AS INTEGER)>0)
 OR (kind IN ('newchat','delivery') AND n=3 AND CAST(CAST(a AS INTEGER) AS TEXT)=a AND CAST(a AS INTEGER)>0 AND CAST(CAST(b AS INTEGER) AS TEXT)=b AND CAST(b AS INTEGER)>0)
 OR (kind='forward' AND n=5 AND a<>'' AND d<>'' AND CAST(CAST(b AS INTEGER) AS TEXT)=b AND CAST(b AS INTEGER)>0 AND CAST(CAST(c AS INTEGER) AS TEXT)=c AND CAST(c AS INTEGER)>0)
 OR (kind='handover' AND n=3 AND instr(a,'/')>1 AND instr(a,'/')<length(a) AND instr(substr(a,instr(a,'/')+1),'/')=0 AND CAST(CAST(b AS INTEGER) AS TEXT)=b AND CAST(b AS INTEGER)>0)`

// Schema installation and conversion share Open's immediate writer transaction.
func ensureNoticeSchema(ctx context.Context, tx *sql.Tx) error {
	var view, table, messages bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='view' AND name='chat_marks'), EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='chat_marks'), EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='telegram_messages')`).Scan(&view, &table, &messages); err != nil {
		return err
	}
	if view {
		if _, err := tx.ExecContext(ctx, `DROP TRIGGER IF EXISTS chat_marks_insert; DROP VIEW chat_marks`); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, schema); err != nil {
		return err
	}
	if messages && !table {
		_, err := tx.ExecContext(ctx, `INSERT INTO chat_marks(key,goal_id,task_id,at) WITH source AS (
   SELECT key,goal_id,task_id,sent_at AS at FROM telegram_messages WHERE chat_id=0 AND message_id=0
  ), valid AS (`+chatMarkSelect+`) SELECT * FROM valid`)
		if err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, `DROP TABLE IF EXISTS telegram_messages; DROP TABLE IF EXISTS briefings;
 CREATE TRIGGER IF NOT EXISTS chat_marks_validate BEFORE INSERT ON chat_marks BEGIN
 SELECT CASE WHEN NOT EXISTS(WITH source AS (SELECT NEW.key AS key, NEW.goal_id AS goal_id, NEW.task_id AS task_id, NEW.at AS at), valid AS (`+chatMarkSelect+`) SELECT 1 FROM valid)
 THEN RAISE(ABORT,'invalid chat mark') END; END;`)
	return err
}
