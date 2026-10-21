package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// DesignTurnNext is an engine-generated message, never a user input.
type DesignTurnNext struct {
	Kind, Text, Model string
}

func checkDesignReply(text string, meta DesignTurnMeta, next *DesignTurnNext) error {
	if strings.TrimSpace(text) == "" && strings.TrimSpace(meta.Notice) == "" {
		return errors.New("design answer must not be empty")
	}
	if meta.Decision != nil && (next != nil || !json.Valid(meta.Decision) || string(meta.Decision) == "null") {
		return errors.New("design question requires a validated decision and no follow-up action")
	}
	if next != nil && (next.Kind != "review" && next.Kind != "revise" || strings.TrimSpace(next.Text) == "") {
		return errors.New("next design turn requires review or revise kind and nonempty text")
	}
	return nil
}

// AnswerDesignTurnThen keeps the reply, decision and next message indivisible.
// Source initialization takes writer authority before testing admission state.
func (s *Store) AnswerDesignTurnThen(ctx context.Context, turn, run int64, text string, meta DesignTurnMeta, at time.Time, next *DesignTurnNext) (err error) {
	if err = checkDesignReply(text, meta, next); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	if err = fillDesignSources(ctx, tx); err != nil {
		return err
	}
	steer, err := designReplySteered(ctx, tx, turn, next)
	if err != nil {
		return err
	}
	if steer {
		if err = finishDesignSteered(ctx, tx, turn, run, meta, at); err != nil {
			return err
		}
		if err = tx.Commit(); err != nil {
			return err
		}
		return ErrDesignSteered
	}
	if next != nil {
		if err = checkDesignFollowup(ctx, tx, turn); err != nil {
			return err
		}
	}
	if err = recordDesignExecution(ctx, tx, turn, run); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE design_turns SET delivery='done',answer=?,notice=?,answered_at=?,run_id=?,answered_model=?,context_used=?,context_window=?,decision=? WHERE id=? AND answer IS NULL AND error='' AND (? IS NULL OR (accepts_choices=1 AND kind<>'review'))`, text, meta.Notice, timestamp(at), run, meta.AnsweredModel, meta.ContextUsed, meta.ContextWindow, nullableDesignChoice(meta.Decision), turn, nullableDesignChoice(meta.Decision))
	if err = affected(res, err, "answer design turn"); err != nil {
		return err
	}
	if next != nil {
		if err = insertDesignFollowup(ctx, tx, turn, *next, at); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func insertDesignFollowup(ctx context.Context, tx *sql.Tx, turn int64, next DesignTurnNext, at time.Time) error {
	if next.Kind == "revise" {
		if _, err := tx.ExecContext(ctx, `UPDATE design_chats SET model=? WHERE id=(SELECT chat_id FROM design_turns WHERE id=?) AND model=''`, next.Model, turn); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO design_turns(chat_id,kind,text,created_at,source_turn_id,accepts_choices,model) SELECT chat_id,?,?,?,id,accepts_choices,CASE WHEN ?='revise' THEN (SELECT model FROM design_chats WHERE id=chat_id) ELSE '' END FROM design_turns WHERE id=?`, next.Kind, next.Text, timestamp(at), next.Kind, turn); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE design_chats SET updated_at=? WHERE id=(SELECT chat_id FROM design_turns WHERE id=?)`, timestamp(at), turn)
	return err
}

func checkDesignFollowup(ctx context.Context, tx *sql.Tx, turn int64) error {
	var chat int64
	if err := tx.QueryRowContext(ctx, `SELECT chat_id FROM design_turns WHERE id=?`, turn).Scan(&chat); err != nil {
		return err
	}
	return checkDesignChoice(ctx, tx, chat)
}

// BeginDesignReviewRegistration checks admission, writes the Goal and links the
// reviewed draft under the same writer authority as input acceptance.
func (s *Store) BeginDesignReviewRegistration(ctx context.Context, chat, turn, run, revision int64, goal string, meta DesignTurnMeta, at time.Time) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	_, err = designChatForWrite(ctx, tx, chat)
	if err != nil {
		return err
	}
	if err = fillDesignSources(ctx, tx); err != nil {
		return err
	}
	if err = pendingDesignTurnForWrite(ctx, tx, chat, turn); err != nil {
		return err
	}
	if err = checkDesignChoice(ctx, tx, chat); err != nil {
		return err
	}
	if err = checkReviewRegistrationSource(ctx, tx, chat, turn, run, revision, goal); err != nil {
		return err
	}
	waiting, err := designInputWaiting(ctx, tx, turn)
	if err != nil {
		return err
	}
	if waiting {
		if err = finishDesignSteered(ctx, tx, turn, run, meta, at); err != nil {
			return err
		}
		if err = tx.Commit(); err != nil {
			return err
		}
		return ErrDesignSteered
	}
	if err = registerDesignDraft(ctx, tx, chat, run, revision, goal, at); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE design_chats SET registering_turn_id=? WHERE id=?`, turn, chat); err != nil {
		return err
	}
	return tx.Commit()
}

func checkReviewRegistrationSource(ctx context.Context, tx *sql.Tx, chat, turn, run, revision int64, goal string) error {
	var proposal string
	err := tx.QueryRowContext(ctx, `SELECT r.result FROM design_turns t JOIN design_turns p ON p.id=t.source_turn_id AND p.chat_id=t.chat_id JOIN runs r ON r.id=p.run_id WHERE t.id=? AND t.chat_id=? AND t.kind='review' AND t.run_id=? AND p.kind IN ('','revise') AND p.answer IS NOT NULL AND p.error='' AND r.stage='design'`, turn, chat, run).Scan(&proposal)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrDesignProposalAbsent
	}
	if err != nil {
		return err
	}
	a := designDraftAction(proposal)
	if a == nil || a.Action != "register" || a.Revision != revision || a.Goal != goal {
		return ErrDesignProposalAbsent
	}
	return nil
}

// FinishDesignReviewRegistration records the outcome even if a stop arrived
// after the Goal transaction. Other inputs remain executable.
func (s *Store) FinishDesignReviewRegistration(ctx context.Context, chat, turn, run int64, answer string, meta DesignTurnMeta, at time.Time) (err error) {
	if strings.TrimSpace(answer) == "" {
		return errors.New("design review registration requires a final answer")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	if _, err = tx.ExecContext(ctx, `UPDATE design_chats SET id=id WHERE id=?`, chat); err != nil {
		return err
	}
	if err = fillDesignSources(ctx, tx); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE design_turns SET delivery='done',answer=?,notice=?,answered_at=?,run_id=?,answered_model=?,context_used=?,context_window=?,error='' WHERE id=? AND chat_id=? AND kind='review' AND answer IS NULL AND error IN ('',?)`, answer, meta.Notice, timestamp(at), run, meta.AnsweredModel, meta.ContextUsed, meta.ContextWindow, turn, chat, DesignTurnStopped)
	if err = affected(res, err, "finish design review registration"); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE design_chats SET registering_turn_id=NULL WHERE id=? AND registering_turn_id=?`, chat, turn); err != nil {
		return err
	}
	return tx.Commit()
}

// designRegisteredRevision never guesses when a saved registration run is unreadable.
func designRegisteredRevision(ctx context.Context, tx *sql.Tx, chat int64, goal string) (int64, error) {
	var run, revision sql.NullInt64
	err := tx.QueryRowContext(ctx, `SELECT d.registered_run,json_extract(r.result,'$.revision') FROM design_drafts d LEFT JOIN runs r ON r.id=d.registered_run WHERE d.chat_id=? AND d.id=?`, chat, goal).Scan(&run, &revision)
	if err != nil {
		return 0, err
	}
	if !run.Valid {
		return 0, nil
	}
	if !revision.Valid || revision.Int64 <= 0 {
		return 0, errors.New("registered design run has no valid revision")
	}
	return revision.Int64, nil
}

func registerDesignDraft(ctx context.Context, tx *sql.Tx, chat, run, revision int64, goal string, at time.Time) error {
	var err error
	var body, linked string
	var current int64
	err = tx.QueryRowContext(ctx, `SELECT revision,body,COALESCE(goal_id,'') FROM design_drafts WHERE chat_id=? AND id=?`, chat, goal).Scan(&current, &body, &linked)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && current != revision) {
		return ErrDesignDraftChanged
	}
	if err != nil {
		return err
	}
	if _, err = designRegisteredRevision(ctx, tx, chat, goal); err != nil {
		return err
	}
	if err = writeDesignGoal(ctx, tx, []byte(body), linked); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE design_drafts SET goal_id=?,registered_at=?,registered_run=? WHERE chat_id=? AND id=?`, goal, timestamp(at), run, chat, goal); err != nil {
		if strings.Contains(err.Error(), ErrDesignAlreadyRegistered.Error()) {
			return ErrDesignAlreadyRegistered
		}
		return err
	}
	return nil
}
