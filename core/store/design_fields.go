package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

const designSourceUnknown = "후속 메시지의 출처를 확인하지 못해 대기합니다. 이전 대화를 확인하고 새 요청을 보내 주세요."

// These indexes follow column addition, not schema application: old tables do
// not yet have the indexed columns when Open first applies schema.sql.
func fillDesignFields(ctx context.Context, db *sql.DB) (err error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	if err = addDesignChatModel(ctx, tx); err != nil {
		return err
	}
	if err = fillDesignSources(ctx, tx); err != nil {
		return err
	}
	// A referenced root's NULL predecessor is an intentional chain start.
	for _, query := range []string{
		`CREATE UNIQUE INDEX IF NOT EXISTS design_request_id ON design_turns(request_id) WHERE request_id<>''`,
		// A completion writer is any update that leaves an unfinished turn complete,
		// so the transition is recorded once here instead of at every writer.
		`CREATE TRIGGER IF NOT EXISTS design_turn_unread AFTER UPDATE OF answer,notice,error ON design_turns WHEN COALESCE(OLD.answer,'')='' AND OLD.notice='' AND OLD.error='' AND (COALESCE(NEW.answer,'')<>'' OR NEW.notice<>'' OR NEW.error<>'') AND NEW.delivery<>'steered' BEGIN UPDATE design_turns SET unread=1 WHERE id=NEW.id; END`,
		`CREATE TRIGGER IF NOT EXISTS design_draft_register_once BEFORE UPDATE OF registered_run ON design_drafts WHEN OLD.registered_run IS NOT NULL AND NEW.registered_run IS NOT OLD.registered_run AND (SELECT json_extract(result,'$.revision') FROM runs WHERE id=NEW.registered_run) IS (SELECT json_extract(result,'$.revision') FROM runs WHERE id=OLD.registered_run) BEGIN SELECT RAISE(ABORT,'design draft revision already registered'); END`,
		`CREATE UNIQUE INDEX IF NOT EXISTS design_answer_source ON design_turns(source_turn_id) WHERE kind='answer'`,
		`UPDATE design_turns SET delivery=CASE WHEN answer IS NOT NULL OR error<>'' THEN 'done' WHEN EXISTS(SELECT 1 FROM runs r WHERE r.id=design_turns.run_id AND r.status='running') THEN 'running' ELSE 'ready' END WHERE delivery IN ('ready','running')`,
		`UPDATE design_turns AS t SET previous_turn_id=(SELECT MAX(p.id) FROM design_turns p WHERE p.chat_id=t.chat_id AND p.id<t.id AND p.kind<>'review' AND ` + designExecutedSQL + `) WHERE previous_turn_id IS NULL AND NOT EXISTS(SELECT 1 FROM design_turns n WHERE n.chat_id=t.chat_id AND n.previous_turn_id=t.id) AND (t.run_id IS NOT NULL AND (t.answer IS NOT NULL OR EXISTS(SELECT 1 FROM runs r WHERE r.id=t.run_id AND r.stage IN ('design','design_review'))))`,
		`UPDATE design_chats AS c SET last_design_turn_id=(SELECT MAX(p.id) FROM design_turns p WHERE p.chat_id=c.id AND p.kind<>'review' AND ` + designExecutedSQL + `) WHERE last_design_turn_id IS NULL`,
	} {
		if _, err = tx.ExecContext(ctx, query); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Hold writer authority through candidate selection so an old writer cannot
// insert an unchecked follow-up between source validation and the pending read.
func (s *Store) pendingDesignTurns(ctx context.Context, where string) (turns []DesignTurn, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer rollback(tx, &err)
	if err = fillDesignSources(ctx, tx); err != nil {
		return nil, err
	}
	turns, err = designTurns(ctx, tx, where)
	if err != nil {
		return nil, err
	}
	return turns, tx.Commit()
}

// Record the first run link in execution order, never completion or input-id
// order. Existing run links and explicit predecessors already own their place.
func recordDesignExecution(ctx context.Context, tx *sql.Tx, id, run int64) error {
	res, err := tx.ExecContext(ctx, `UPDATE design_turns SET previous_turn_id=(SELECT last_design_turn_id FROM design_chats WHERE id=design_turns.chat_id) WHERE id=? AND run_id IS NULL AND previous_turn_id IS NULL AND answer IS NULL AND error='' AND kind<>'review' AND EXISTS(SELECT 1 FROM runs WHERE id=? AND stage='design') AND NOT EXISTS(SELECT 1 FROM design_chats WHERE id=design_turns.chat_id AND last_design_turn_id=design_turns.id)`, id, run)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil || n == 0 {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE design_chats SET last_design_turn_id=? WHERE id=(SELECT chat_id FROM design_turns WHERE id=?)`, id, id)
	return err
}

// A run or a published answer identifies execution, unlike a pending input or
// the old UI's run-less confirmation messages.
const designExecutedSQL = `p.run_id IS NOT NULL AND (p.answer IS NOT NULL OR EXISTS(SELECT 1 FROM runs r WHERE r.id=p.run_id AND r.stage='design'))`

type designSourceRow struct {
	id, parent                                       int64
	kind, parentKind, answer, failure, stage, result string
}

// The ordinal rule is exclusively for the pre-queue format. Once written, a
// source is never inferred again. The first write also serializes concurrent Open.
func fillDesignSources(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, `UPDATE design_turns SET id=id WHERE source_turn_id IS NULL AND kind IN ('review','revise')`); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT t.id,t.kind,COALESCE(p.id,0),COALESCE(p.kind,''),COALESCE(p.answer,''),COALESCE(p.error,''),COALESCE(r.stage,''),COALESCE(r.result,'') FROM design_turns t LEFT JOIN design_turns p ON p.id=(SELECT MAX(b.id) FROM design_turns b WHERE b.chat_id=t.chat_id AND b.id<t.id) LEFT JOIN runs r ON r.id=p.run_id WHERE t.source_turn_id IS NULL AND t.kind IN ('review','revise') ORDER BY t.id`)
	if err != nil {
		return err
	}
	var entries []designSourceRow
	for rows.Next() {
		var row designSourceRow
		if err := rows.Scan(&row.id, &row.kind, &row.parent, &row.parentKind, &row.answer, &row.failure, &row.stage, &row.result); err != nil {
			return errors.Join(err, rows.Close())
		}
		entries = append(entries, row)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for _, row := range entries {
		if err := writeDesignSource(ctx, tx, row); err != nil {
			return err
		}
	}
	return nil
}

func writeDesignSource(ctx context.Context, tx *sql.Tx, row designSourceRow) error {
	if !validDesignSource(row) {
		_, err := tx.ExecContext(ctx, `UPDATE design_turns SET error=? WHERE id=? AND answer IS NULL AND error='' AND source_turn_id IS NULL`, designSourceUnknown, row.id)
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE design_turns SET source_turn_id=?,accepts_choices=(SELECT accepts_choices FROM design_turns WHERE id=?) WHERE id=? AND source_turn_id IS NULL`, row.parent, row.parent, row.id)
	return err
}

func validDesignSource(row designSourceRow) bool {
	if row.parent == 0 || row.answer == "" || row.failure != "" {
		return false
	}
	if row.kind == "review" {
		a := designDraftAction(row.result)
		if row.stage != "design" || a == nil {
			return false
		}
		switch row.parentKind {
		case "", "revise":
			return true
		case "answer":
			return a.Action == "review"
		default:
			return false
		}
	}
	var value struct {
		Revision int64  `json:"revision"`
		Goal     string `json:"goal"`
		Review   *struct {
			Verdict string `json:"verdict"`
		} `json:"review"`
	}
	return row.parentKind == "review" && row.stage == "design_review" && json.Unmarshal([]byte(row.result), &value) == nil && value.Revision > 0 && value.Goal != "" && value.Review != nil && value.Review.Verdict == "changes_requested"
}
