package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

var ErrTellEmpty = errors.New("tell text must not be empty")

// Tell answers the oldest open question when there is one, otherwise it is a plain instruction.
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
	if _, err := tx.ExecContext(ctx, humanQuestionsSQL(humanTaskSQL)+`INSERT INTO task_inputs(goal_id,task_id,kind,body,created_at,source_run,source_question)
 SELECT ?1,?2,CASE WHEN question IS NULL THEN 'tell' ELSE 'human_answer' END,?3,?4,
 (SELECT id FROM runs WHERE goal_id=?1 AND task_id=?2 ORDER BY id DESC LIMIT 1),question
 FROM (SELECT MIN(id) AS question FROM task_questions)`, ref.GoalID, ref.ID, text, timestamp(time.Now())); err != nil {
		return fmt.Errorf("append task input: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit tell: %w", err)
	}
	return nil
}
