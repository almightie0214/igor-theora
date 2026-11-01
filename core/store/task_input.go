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

var ErrTellEmpty = errors.New("tell text must not be empty")

func (s *Store) Tell(ctx context.Context, ref graph.TaskRef, text, by string) (err error) {
	if strings.TrimSpace(text) == "" {
		return ErrTellEmpty
	}
	if err := checkBy(by); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tell: %w", err)
	}
	defer rollback(tx, &err)
	if _, err := scanTask(tx.QueryRowContext(ctx, "SELECT "+taskColumns+" FROM tasks WHERE goal_id=? AND id=?", ref.GoalID, ref.ID)); err != nil {
		return err
	}
	var runID int64
	err = tx.QueryRowContext(ctx, "SELECT id FROM runs WHERE goal_id=? AND task_id=? ORDER BY id DESC LIMIT 1", ref.GoalID, ref.ID).Scan(&runID)
	if errors.Is(err, sql.ErrNoRows) {
		if err := tellBeforeRun(ctx, tx, ref.GoalID, ref.ID, text, time.Now()); err != nil {
			return err
		}
	} else {
		if err != nil {
			return fmt.Errorf("read tell run: %w", err)
		}
		message := map[string]any{"operator_message": map[string]string{"by": by, "text": text}}
		if err := appendNote(ctx, tx, runID, message, time.Now()); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit tell: %w", err)
	}
	return nil
}

func taskInputAddSQL() string {
	return `CREATE TRIGGER task_inputs_add AFTER INSERT ON events
 WHEN NEW.kind='note' AND CASE WHEN json_valid(NEW.payload)
 THEN json_type(NEW.payload,'$.operator_message')='object' OR json_type(NEW.payload,'$.task_chat_answer')='object' END BEGIN
 ` + taskInputInsertSQL() + `;
 ` + taskChatAnswerInputSQL() + `;
 END`
}

func taskInputInsertSQL() string {
	return `INSERT INTO task_inputs(goal_id,task_id,kind,body,created_at,source_event,source_run,source_question)
 SELECT goal_id,task_id,CASE WHEN question IS NULL THEN 'tell' ELSE 'human_answer' END,
 COALESCE(json_extract(NEW.payload,'$.operator_message.text'),''),NEW.at,NEW.seq,NEW.run_id,question
 FROM (SELECT r.goal_id,r.task_id,(` + humanQuestionsSQL(`SELECT r.goal_id,r.task_id`) + `SELECT MIN(q.seq) FROM human_questions q) AS question
 FROM (` + runTaskSQL("NEW.run_id") + `) r)
 WHERE CASE WHEN json_valid(NEW.payload) THEN json_type(NEW.payload,'$.operator_message') END='object'`
}
