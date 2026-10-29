package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

var ErrTaskChatUnfinished = errors.New("task chat belongs to an unfinished task")

const taskQuestionSourceSQL = `SELECT q.at,t.seq FROM human_questions q JOIN tasks t ON t.goal_id=q.goal_id AND t.id=q.task_id WHERE q.seq=?3 AND t.status<>'done' AND NOT (t.status='blocked' AND substr(COALESCE(t.blocked_reason,''),1,8)='closed: ')`

// PutTaskQuestion prepares a display link; callers do not dispatch a designer for this turn.
// The transaction form also lets the question owner commit its result and display together.
func (s *Store) PutTaskQuestion(ctx context.Context, ref graph.TaskRef, question int64, model, mode, body string, at time.Time) (chat, turn int64, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer rollback(tx, &err)
	chat, turn, err = putTaskQuestion(ctx, tx, ref, question, model, mode, body, at)
	if err != nil {
		return 0, 0, err
	}
	return chat, turn, tx.Commit()
}

func putTaskQuestion(ctx context.Context, tx *sql.Tx, ref graph.TaskRef, question int64, model, mode, body string, at time.Time) (chat, turn int64, err error) {
	if ref.GoalID == "" || ref.ID == "" || question <= 0 || strings.TrimSpace(body) == "" {
		return 0, 0, errors.New("task question requires a task, question seq and display body")
	}
	var stored, goal, task string
	err = tx.QueryRowContext(ctx, `SELECT c.id,t.id,c.task_goal_id,c.task_id,t.answer FROM design_turns t JOIN design_chats c ON c.id=t.chat_id WHERE t.task_question_seq=?`, question).Scan(&chat, &turn, &goal, &task, &stored)
	if err == nil {
		if goal != ref.GoalID || task != ref.ID || stored != body {
			return 0, 0, errors.New("task question display differs from its stored source")
		}
		return chat, turn, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, 0, err
	}
	var accepted string
	var seq int64
	// The inbox reader owns current execution and unanswered-question semantics.
	err = tx.QueryRowContext(ctx, humanQuestionsSQL(humanTaskSQL)+taskQuestionSourceSQL, ref.GoalID, ref.ID, question).Scan(&accepted, &seq)
	if err != nil {
		return 0, 0, fmt.Errorf("read task question source: %w", err)
	}
	chat, err = taskQuestionChat(ctx, tx, ref, seq, model, mode, at)
	if err != nil {
		return 0, 0, err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO design_turns(chat_id,kind,delivery,request_id,task_question_seq,text,created_at) VALUES(?,'task_question','done',?,?,'',?)`, chat, fmt.Sprintf("task-question:%d", question), question, accepted)
	if err != nil {
		return 0, 0, err
	}
	turn, err = res.LastInsertId()
	if err != nil {
		return 0, 0, err
	}
	// Completion uses the same unread transition as every other reply writer.
	if _, err = tx.ExecContext(ctx, `UPDATE design_turns SET answer=?,answered_at=? WHERE id=?`, body, accepted, turn); err != nil {
		return 0, 0, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE design_chats SET updated_at=? WHERE id=?`, timestamp(at), chat)
	return chat, turn, err
}

func taskQuestionChat(ctx context.Context, tx *sql.Tx, ref graph.TaskRef, seq int64, model, mode string, at time.Time) (int64, error) {
	var chat int64
	err := tx.QueryRowContext(ctx, `SELECT id FROM design_chats WHERE task_goal_id=? AND task_id=?`, ref.GoalID, ref.ID).Scan(&chat)
	if err == nil {
		return chat, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	if err := checkDesignChatScope(mode, nil); err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO design_chats(task_goal_id,task_id,title,model,mode,folders,created_at,updated_at) VALUES(?,?,?,?,?,'[]',?,?)`, ref.GoalID, ref.ID, fmt.Sprintf("T-%d", seq), model, mode, timestamp(at), timestamp(at))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}
