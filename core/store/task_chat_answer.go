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

type TaskAnswer struct {
	Question int64  `json:"question"`
	Text     string `json:"text"`
}

// CheckTaskAnswers is advisory; publication repeats these checks in its transaction.
func (s *Store) CheckTaskAnswers(ctx context.Context, turn, run int64, answers []TaskAnswer) (err error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	_, err = checkTaskAnswers(ctx, tx, turn, run, answers)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func checkTaskAnswers(ctx context.Context, tx *sql.Tx, turn, run int64, answers []TaskAnswer) (graph.TaskRef, error) {
	ref, err := taskChatAnswerOwner(ctx, tx, turn, run)
	if err != nil {
		return ref, err
	}
	seen := make(map[int64]bool, len(answers))
	for _, answer := range answers {
		if answer.Question <= 0 || strings.TrimSpace(answer.Text) == "" || !utf8.ValidString(answer.Text) || seen[answer.Question] {
			return ref, errors.New("task answer requires a unique positive question and nonempty UTF-8 text")
		}
		seen[answer.Question] = true
		var answered, open bool
		if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM task_inputs WHERE kind='human_answer' AND source_question=?)`, answer.Question).Scan(&answered); err != nil {
			return ref, err
		}
		if answered {
			return ref, errors.New("task question already answered by another input")
		}
		if err = tx.QueryRowContext(ctx, humanQuestionsSQL(humanTaskSQL)+`SELECT EXISTS(`+taskQuestionSourceSQL+`)`, ref.GoalID, ref.ID, answer.Question).Scan(&open); err != nil {
			return ref, fmt.Errorf("read current task answer question: %w", err)
		}
		if !open {
			return ref, errors.New("task chat answer requires an open question of this Task")
		}
	}
	return ref, nil
}

func insertTaskAnswers(ctx context.Context, tx *sql.Tx, turn, run int64, answers []TaskAnswer, at time.Time) error {
	ref, err := checkTaskAnswers(ctx, tx, turn, run, answers)
	if err != nil {
		return err
	}
	for _, answer := range answers {
		if _, err = tx.ExecContext(ctx, `INSERT INTO task_inputs(goal_id,task_id,kind,body,created_at,source_turn,source_question,source_run)
 VALUES(?,?,'human_answer',?,?,?,?,?)`, ref.GoalID, ref.ID, answer.Text, timestamp(at), turn, answer.Question, run); err != nil {
			return fmt.Errorf("append task chat answer: %w", err)
		}
	}
	return nil
}

func taskChatAnswerOwner(ctx context.Context, tx *sql.Tx, turn, run int64) (ref graph.TaskRef, err error) {
	var request string
	err = tx.QueryRowContext(ctx, `SELECT c.task_goal_id,c.task_id,t.request_id FROM design_chats c
	 JOIN design_turns t ON t.chat_id=c.id JOIN runs r ON r.id=t.run_id
	 WHERE t.id=? AND r.id=? AND c.task_goal_id<>'' AND c.task_id<>''
	 AND t.kind IN ('','answer') AND t.delivery='running' AND t.answer IS NULL AND t.error=''
	 AND (t.kind='' OR EXISTS(SELECT 1 FROM design_turns q WHERE q.id=t.source_turn_id AND q.chat_id=c.id AND q.decision IS NOT NULL))
	 AND r.stage='design' AND r.goal_id=? AND r.task_id=? AND r.status='running'`, turn, run, DesignGoal, DesignTask).Scan(&ref.GoalID, &ref.ID, &request)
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
