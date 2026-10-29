package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/graph"
)

var ErrTaskChatUnfinished = errors.New("task chat belongs to an unfinished task")

// FinishTaskAdvisor commits the canonical result and question display together.
func (s *Store) FinishTaskAdvisor(ctx context.Context, id int64, status string, fail graph.Failure, result string, usage Usage, at time.Time, model, mode, display string) (question, chat int64, err error) {
	if err = checkRunFinish(status, fail, usage); err != nil {
		return 0, 0, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer rollback(tx, &err)
	run, err := scanRun(tx.QueryRowContext(ctx, "SELECT "+runColumns+" FROM runs WHERE id=?", id))
	if err != nil {
		return 0, 0, err
	}
	value, err := taskQuestionResult(run, status, fail, result)
	if err != nil {
		return 0, 0, err
	}
	if err = finishAdvisor(ctx, tx, run, status, fail, result, usage, at); err != nil {
		return 0, 0, err
	}
	if value.Verdict == "human" {
		question, chat, err = taskAdvisorDisplay(ctx, tx, run, model, mode, display, at)
		if err != nil {
			return 0, 0, err
		}
	}
	return question, chat, tx.Commit()
}

func taskQuestionResult(run Run, status string, fail graph.Failure, result string) (value advisorValue, err error) {
	if run.Status != "running" && (run.Status != status || run.Failure != fail || run.Result != result) {
		return value, errors.New("advisor result already finalized with different content")
	}
	if status == "succeeded" {
		if err = json.Unmarshal([]byte(result), &value); err != nil {
			return value, err
		}
	}
	if run.Status == "running" && value.Verdict == "human" {
		err = value.checkTaskQuestion()
	}
	return value, err
}

func taskQuestionExecution(ctx context.Context, tx *sql.Tx, parent int64) error {
	var id int64
	err := tx.QueryRowContext(ctx, humanExecutionSQL(runTaskSQL("?1"))+`SELECT e.id FROM execution_runs e JOIN tasks t
	 ON t.goal_id=e.goal_id AND t.id=e.task_id WHERE e.id=?1 AND e.stage='implement' AND t.status='running'
	 AND EXISTS(SELECT 1 FROM execution_runs active WHERE active.goal_id=e.goal_id AND active.task_id=e.task_id AND active.stage='implement' AND active.status='running' AND active.parent_run IS NULL)
	 AND EXISTS(SELECT 1 FROM run_control WHERE id=1 AND task_inputs_active=1)`, parent).Scan(&id)
	if err != nil {
		return fmt.Errorf("task question requires its current active implement execution: %w", err)
	}
	return nil
}

func taskAdvisorDisplay(ctx context.Context, tx *sql.Tx, run Run, model, mode, display string, at time.Time) (int64, int64, error) {
	var ref graph.TaskRef
	if err := tx.QueryRowContext(ctx, runTaskSQL("?1"), run.ParentRun).Scan(&ref.GoalID, &ref.ID); err != nil {
		return 0, 0, err
	}
	var question int64
	if err := tx.QueryRowContext(ctx, `SELECT seq FROM events WHERE run_id=? AND kind='note' AND json_type(payload,'$.human_question')='object' ORDER BY seq LIMIT 1`, run.ID).Scan(&question); err != nil {
		return 0, 0, err
	}
	chat, _, err := completeTaskQuestion(ctx, tx, ref, question, model, mode, display, at)
	if chat == 0 || err != nil {
		return 0, 0, err
	}
	return question, chat, nil
}

func (value advisorValue) checkTaskQuestion() error {
	switch value.Category {
	case "login", "account", "outcome":
	default:
		return errors.New("human question requires login, account or outcome category")
	}
	for _, text := range []string{value.Need, value.Reason, value.Recommendation} {
		if !utf8.ValidString(text) || strings.TrimSpace(text) == "" || strings.ContainsAny(text, "\r\n\x00") {
			return errors.New("human question fields must be nonempty UTF-8 single lines")
		}
	}
	return nil
}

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

// CompleteTaskQuestion omits an unshown question that is no longer current.
// Its writer lock keeps a concurrent answer or new execution from reviving the question.
func (s *Store) CompleteTaskQuestion(ctx context.Context, ref graph.TaskRef, question int64, model, mode, body string, at time.Time) (chat, turn int64, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer rollback(tx, &err)
	chat, turn, err = completeTaskQuestion(ctx, tx, ref, question, model, mode, body, at)
	if err != nil {
		return 0, 0, err
	}
	return chat, turn, tx.Commit()
}

func completeTaskQuestion(ctx context.Context, tx *sql.Tx, ref graph.TaskRef, question int64, model, mode, body string, at time.Time) (int64, int64, error) {
	var current, shown bool
	if err := tx.QueryRowContext(ctx, humanQuestionsSQL(humanTaskSQL)+`SELECT EXISTS(`+taskQuestionSourceSQL+`),EXISTS(SELECT 1 FROM design_turns WHERE task_question_seq=?3)`, ref.GoalID, ref.ID, question).Scan(&current, &shown); err != nil {
		return 0, 0, err
	}
	if !current && !shown {
		return 0, 0, nil
	}
	return putTaskQuestion(ctx, tx, ref, question, model, mode, body, at)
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
