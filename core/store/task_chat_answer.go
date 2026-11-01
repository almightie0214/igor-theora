package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/graph"
)

// AnswerTaskChat records one Task answer with its accepting design turn.
func (s *Store) AnswerTaskChat(ctx context.Context, chat, turn, run, question int64, text string, at time.Time) (id int64, err error) {
	if min(chat, turn, run, question) <= 0 || strings.TrimSpace(text) == "" || !utf8.ValidString(text) {
		return 0, errors.New("task answer requires chat, turn, run, question and nonempty UTF-8 text")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer rollback(tx, &err)
	// A durable acceptance survives completion, restart and a new run for the same input.
	id, err = taskChatAnswerExisting(ctx, tx, chat, turn, question, text)
	if err == nil {
		return id, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	ref, err := taskChatAnswerOwner(ctx, tx, chat, turn, run)
	if err != nil {
		return 0, err
	}
	var open bool
	if err = tx.QueryRowContext(ctx, humanQuestionsSQL(humanTaskSQL)+`SELECT EXISTS(`+taskQuestionSourceSQL+`)`, ref.GoalID, ref.ID, question).Scan(&open); err != nil {
		return 0, fmt.Errorf("read current task answer question: %w", err)
	}
	if !open {
		return 0, errors.New("task chat answer requires an open question of this Task")
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO task_inputs(goal_id,task_id,kind,body,created_at,source_turn,source_question,source_run)
 VALUES(?,?,'human_answer',?,?,?,?,?)`, ref.GoalID, ref.ID, text, timestamp(at), turn, question, run)
	if err != nil {
		return 0, fmt.Errorf("append task chat answer: %w", err)
	}
	if id, err = res.LastInsertId(); err != nil {
		return 0, fmt.Errorf("read accepted task chat answer: %w", err)
	}
	return id, tx.Commit()
}

func taskChatAnswerExisting(ctx context.Context, tx *sql.Tx, chat, turn, question int64, text string) (int64, error) {
	var id, source, owner int64
	var body string
	err := tx.QueryRowContext(ctx, `SELECT i.id,COALESCE(i.source_turn,0),COALESCE(t.chat_id,0),i.body FROM task_inputs i LEFT JOIN design_turns t ON t.id=i.source_turn
 WHERE i.kind='human_answer' AND i.source_question=?`, question).Scan(&id, &source, &owner, &body)
	if err != nil {
		return 0, err
	}
	if source != turn || owner != chat || body != text {
		return 0, errors.New("task question already answered by another input")
	}
	return id, nil
}

func taskChatAnswerOwner(ctx context.Context, tx *sql.Tx, chat, turn, run int64) (ref graph.TaskRef, err error) {
	var request string
	err = tx.QueryRowContext(ctx, `SELECT c.task_goal_id,c.task_id,t.request_id FROM design_chats c
	 JOIN design_turns t ON t.chat_id=c.id JOIN runs r ON r.id=t.run_id
	 WHERE c.id=? AND t.id=? AND r.id=? AND c.task_goal_id<>'' AND c.task_id<>''
	 AND t.kind IN ('','answer') AND t.delivery='running' AND t.answer IS NULL AND t.error=''
	 AND (t.kind='' OR EXISTS(SELECT 1 FROM design_turns q WHERE q.id=t.source_turn_id AND q.chat_id=c.id AND q.decision IS NOT NULL))
	 AND r.stage='design' AND r.goal_id=? AND r.task_id=? AND r.status='running'`, chat, turn, run, DesignGoal, DesignTask).Scan(&ref.GoalID, &ref.ID, &request)
	if err != nil {
		return ref, fmt.Errorf("read task answer human input owner: %w", err)
	}
	if err = checkDesignUserRequest(request); err != nil {
		return ref, err
	}
	steered, err := designSteerPending(ctx, tx, turn)
	if err != nil {
		return ref, err
	}
	if steered {
		return ref, ErrDesignSteered
	}
	return ref, nil
}
