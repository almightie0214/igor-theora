package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

// Engine-generated, never a user input.
type DesignTurnNext struct {
	Kind, Text, Model string
}

func checkDesignReply(text string, meta DesignTurnMeta, next *DesignTurnNext) error {
	if strings.TrimSpace(text) == "" && strings.TrimSpace(meta.Notice) == "" {
		return errors.New("design answer must not be empty")
	}
	if len(meta.TaskAnswers) > 0 && (meta.Decision != nil || next != nil) {
		return errors.New("task answers require a design reply without a decision or follow-up action")
	}
	if meta.Decision != nil && (next != nil || !json.Valid(meta.Decision) || string(meta.Decision) == "null") {
		return errors.New("design question requires a validated decision and no follow-up action")
	}
	if next != nil && (next.Kind != "review" && next.Kind != "revise" || strings.TrimSpace(next.Text) == "") {
		return errors.New("next design turn requires review or revise kind and nonempty text")
	}
	return nil
}

func (s *Store) AnswerDesignTurnThen(ctx context.Context, turn, run int64, text string, meta DesignTurnMeta, at time.Time, next *DesignTurnNext) (err error) {
	if err = checkDesignReply(text, meta, next); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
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
	if len(meta.TaskAnswers) > 0 {
		if err = insertTaskAnswers(ctx, tx, turn, run, meta.TaskAnswers, at); err != nil {
			return err
		}
	}
	if err = recordDesignExecution(ctx, tx, turn, run); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE design_turns SET delivery='done',answer=?,notice=?,answered_at=?,run_id=?,answered_model=?,context_used=?,context_window=?,decision=? WHERE id=? AND answer IS NULL AND error='' AND (? IS NULL OR (accepts_choices=1 AND ((kind='review')=(COALESCE(json_extract(?,'$.kind'),'')='register'))))`, text, meta.Notice, timestamp(at), run, meta.AnsweredModel, meta.ContextUsed, meta.ContextWindow, nullableDesignChoice(meta.Decision), turn, nullableDesignChoice(meta.Decision), nullableDesignChoice(meta.Decision))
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

// Same writer authority as input acceptance.
func (s *Store) BeginDesignReviewRegistration(ctx context.Context, chat, turn, run, revision int64, draft string, meta DesignTurnMeta, at time.Time) (goalID string, started bool, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", false, err
	}
	defer rollback(tx, &err)
	_, err = designChatForWrite(ctx, tx, chat)
	if err != nil {
		return "", false, err
	}
	if err = pendingDesignTurnForWrite(ctx, tx, chat, turn); err != nil {
		return "", false, err
	}
	if err = checkDesignChoice(ctx, tx, chat); err != nil {
		return "", false, err
	}
	if err = checkReviewRegistrationSource(ctx, tx, chat, turn, run, revision, draft); err != nil {
		return "", false, err
	}
	waiting, err := designInputWaiting(ctx, tx, turn)
	if err != nil {
		return "", false, err
	}
	if waiting {
		if err = finishDesignSteered(ctx, tx, turn, run, meta, at); err != nil {
			return "", false, err
		}
		if err = tx.Commit(); err != nil {
			return "", false, err
		}
		return "", false, ErrDesignSteered
	}
	goalID, _, started, err = registerDesignDraft(ctx, tx, chat, run, revision, draft, at)
	if err != nil {
		return goalID, false, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE design_chats SET registering_turn_id=? WHERE id=?`, turn, chat); err != nil {
		return "", false, err
	}
	if err = tx.Commit(); err != nil {
		return "", false, err
	}
	return goalID, started, nil
}

func checkReviewRegistrationSource(ctx context.Context, tx *sql.Tx, chat, turn, run, revision int64, draft string) error {
	var proposal string
	err := tx.QueryRowContext(ctx, `SELECT r.result FROM design_turns t JOIN design_turns p ON p.id=t.source_turn_id AND p.chat_id=t.chat_id JOIN runs r ON r.id=p.run_id WHERE t.id=? AND t.chat_id=? AND t.kind='review' AND t.run_id=? AND p.kind IN ('','revise') AND p.answer IS NOT NULL AND p.error='' AND r.stage='design'`, turn, chat, run).Scan(&proposal)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrDesignProposalAbsent
	}
	if err != nil {
		return err
	}
	a := designDraftAction(proposal)
	if a == nil || a.Action != "register" || a.Revision != revision || a.Draft != draft {
		return ErrDesignProposalAbsent
	}
	return nil
}

// Records the outcome even if a stop arrived after the Goal transaction; other inputs stay executable.
func (s *Store) FinishDesignReviewRegistration(ctx context.Context, chat, turn, run int64, answer string, meta DesignTurnMeta, at time.Time) (err error) {
	if strings.TrimSpace(answer) == "" || len(meta.TaskAnswers) > 0 {
		return errors.New("design review registration requires a final answer without Task answers")
	}
	if err = checkDesignReply(answer, meta, nil); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	waiting, err := designInputWaiting(ctx, tx, turn)
	if err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE design_turns SET delivery='done',answer=?,notice=?,answered_at=?,run_id=?,answered_model=?,context_used=?,context_window=?,decision=CASE WHEN error='' AND NOT ? THEN ? ELSE NULL END,error='' WHERE id=? AND chat_id=? AND kind='review' AND answer IS NULL AND error IN ('',?) AND (? IS NULL OR (accepts_choices=1 AND json_extract(?,'$.kind')='register'))`, answer, meta.Notice, timestamp(at), run, meta.AnsweredModel, meta.ContextUsed, meta.ContextWindow, waiting, nullableDesignChoice(meta.Decision), turn, chat, DesignTurnStopped, nullableDesignChoice(meta.Decision), nullableDesignChoice(meta.Decision))
	if err = affected(res, err, "finish design review registration"); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE design_chats SET registering_turn_id=NULL WHERE id=? AND registering_turn_id=?`, chat, turn); err != nil {
		return err
	}
	return tx.Commit()
}

// designRegisteredRevision never guesses when a saved registration run is unreadable.
func designRegisteredRevision(ctx context.Context, tx *sql.Tx, chat int64, draft string) (int64, error) {
	var run, revision sql.NullInt64
	err := tx.QueryRowContext(ctx, `SELECT d.registered_run,json_extract(r.result,'$.revision') FROM design_drafts d LEFT JOIN runs r ON r.id=d.registered_run WHERE d.chat_id=? AND d.id=?`, chat, draft).Scan(&run, &revision)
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

func registerDesignDraft(ctx context.Context, tx *sql.Tx, chat, run, revision int64, draft string, at time.Time) (string, []byte, bool, error) {
	var body, existingGoal string
	var current int64
	err := tx.QueryRowContext(ctx, `SELECT revision,body,COALESCE(goal_id,'') FROM design_drafts WHERE chat_id=? AND id=?`, chat, draft).Scan(&current, &body, &existingGoal)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && current != revision) {
		return "", nil, false, ErrDesignDraftChanged
	}
	if err != nil {
		return "", nil, false, err
	}
	if _, err = designRegisteredRevision(ctx, tx, chat, draft); err != nil {
		return "", nil, false, err
	}
	specGoal, _, _, err := graph.ParseDraftGoalSpec([]byte(body))
	if err != nil {
		return "", nil, false, err
	}
	var before map[string]graph.Task
	if specGoal.ID != "" {
		before, err = readGoalUpdateTasks(ctx, tx, specGoal.ID)
		if err != nil {
			return "", nil, false, err
		}
	}
	goalID, updatedBody, err := writeDesignGoal(ctx, tx, chat, []byte(body))
	if err != nil {
		return "", nil, false, err
	}
	started, err := startDesignTasks(ctx, tx, goalID, before)
	if err != nil {
		return "", nil, false, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE design_drafts SET goal_id=?,body=?,registered_at=?,registered_run=? WHERE chat_id=? AND id=?`, goalID, string(updatedBody), timestamp(at), run, chat, draft); err != nil {
		if strings.Contains(err.Error(), ErrDesignAlreadyRegistered.Error()) {
			return existingGoal, nil, false, ErrDesignAlreadyRegistered
		}
		return "", nil, false, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE design_chats SET draft=? WHERE id=? AND draft_id=?`, string(updatedBody), chat, draft); err != nil {
		return "", nil, false, err
	}
	return goalID, updatedBody, started, nil
}
