package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

type AnswerWait struct {
	ID        int64     `json:"id"`
	StartedAt time.Time `json:"started_at"`
	Deadline  time.Time `json:"deadline"`
}

// failureHumanQuestionSQL names the question of this failure run's latest advice request.
const failureHumanQuestionSQL = `SELECT hq.id FROM advisor_requests ar
 JOIN human_questions hq ON hq.advisor_run=ar.run_id
 JOIN runs child ON child.id=ar.run_id AND child.parent_run=r.id AND child.stage='advisor' AND child.status='succeeded'
 JOIN attempt_advice a ON a.run_id=ar.advice_run
 WHERE ar.advice_run=r.id AND a.applied_decision IS NULL
 AND child.id>COALESCE((SELECT q.advisor_run FROM task_inputs i JOIN human_questions q ON q.id=i.source_question WHERE i.id=a.answer_input),0)`

// Failure parents wait only for the question belonging to their current choice.
const taskInputWaitScope = `(r.stage='implement' AND NOT EXISTS(SELECT 1 FROM attempt_advice advice WHERE advice.run_id=r.id)
 OR i.kind='human_answer' AND i.source_question IN (` + failureHumanQuestionSQL + `))`

func humanQuestionQuery() string {
	return humanQuestionsSQL(runTaskSQL("?1")) + `SELECT q.id FROM runs r CROSS JOIN task_questions q
 WHERE r.id=?1 AND r.id IN (SELECT id FROM execution_runs)
 AND (r.stage='implement' AND NOT EXISTS(SELECT 1 FROM attempt_advice advice WHERE advice.run_id=r.id)
 OR q.id IN (` + failureHumanQuestionSQL + `)) ORDER BY q.id LIMIT 1`
}

func (s *Store) HasHumanQuestion(ctx context.Context, runID int64) (bool, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, humanQuestionQuery(), runID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return id != 0, err
}

func (s *Store) BeginAnswerWait(ctx context.Context, runID int64, at time.Time, duration time.Duration) (out AnswerWait, err error) {
	if at.IsZero() || duration <= 0 {
		return out, fmt.Errorf("answer wait requires start time and positive duration")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer rollback(tx, &err)
	if err = answerWaitExecution(ctx, tx, runID); err != nil {
		return out, err
	}
	var pending bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM task_inputs i JOIN runs r
 ON i.goal_id=r.goal_id AND i.task_id=r.task_id WHERE r.id=? AND i.delivered_run IS NULL
 AND `+taskInputWaitScope+`)`, runID).Scan(&pending); err != nil {
		return out, err
	}
	if pending {
		return out, nil
	}
	if err = tx.QueryRowContext(ctx, humanQuestionQuery(), runID).Scan(&out.ID); err != nil {
		return out, fmt.Errorf("find unanswered human question: %w", err)
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO answer_waits(question_id,run_id,started_at,deadline) VALUES(?,?,?,?)
 ON CONFLICT(question_id) DO UPDATE SET run_id=excluded.run_id,ended_at=NULL`, out.ID, runID,
		at.UTC().Format("2006-01-02T15:04:05.000000000Z"), at.Add(duration).UTC().Format("2006-01-02T15:04:05.000000000Z"))
	if err = affected(result, err, "begin answer wait"); err != nil {
		return AnswerWait{}, err
	}
	out, err = scanAnswerWait(tx.QueryRowContext(ctx, `SELECT question_id,started_at,deadline FROM answer_waits WHERE question_id=?`, out.ID))
	if err != nil {
		return AnswerWait{}, err
	}
	return out, tx.Commit()
}

func answerWaitExecution(ctx context.Context, tx *sql.Tx, runID int64) error {
	var status string
	var selected bool
	if err := tx.QueryRowContext(ctx, answerWaitCurrentSQL, runID).Scan(&status, &selected); err != nil {
		return fmt.Errorf("answer wait requires a current running Task execution: %w", err)
	}
	if status == "failed" {
		run, err := scanRun(tx.QueryRowContext(ctx, "SELECT "+runColumns+" FROM runs WHERE id=?", runID))
		if err != nil {
			return err
		}
		body, err := attemptAdviceBody(ctx, tx, run)
		if err != nil {
			return err
		}
		if err := checkFailureSource(ctx, tx, runID, body); err != nil {
			return err
		}
		if !selected {
			return ErrTaskInputStopped
		}
	}
	return nil
}

var answerWaitCurrentSQL = humanExecutionSQL(runTaskSQL("?1")) + `SELECT r.status,t.execution_selected
 FROM runs r JOIN execution_runs current ON current.id=r.id
 JOIN tasks t ON t.goal_id=r.goal_id AND t.id=r.task_id
 WHERE r.id=?1 AND (r.stage='implement' AND r.status='running' OR r.status='failed' AND r.parent_run IS NULL
 AND EXISTS(SELECT 1 FROM attempt_advice a WHERE a.run_id=r.id))
 AND t.status='running' AND r.attempt=t.attempt
 AND NOT EXISTS(SELECT 1 FROM attempt_advice a WHERE a.run_id=r.id AND a.applied_decision IS NOT NULL)`

var taskAnswerWaitSQL = humanExecutionSQL(humanTaskSQL) + `SELECT w.question_id,w.started_at,w.deadline
 FROM execution_runs r JOIN answer_waits w ON w.run_id=r.id
 WHERE w.ended_at IS NULL ORDER BY w.question_id DESC LIMIT 1`

func scanAnswerWait(row *sql.Row) (out AnswerWait, err error) {
	var start, deadline string
	if err = row.Scan(&out.ID, &start, &deadline); err != nil {
		return out, err
	}
	out.StartedAt, err = time.Parse(time.RFC3339Nano, start)
	if err != nil {
		return AnswerWait{}, fmt.Errorf("decode answer wait: %w", err)
	}
	out.Deadline, err = time.Parse(time.RFC3339Nano, deadline)
	return out, err
}

func (s *Store) TaskAnswerWait(ctx context.Context, ref graph.TaskRef) (AnswerWait, error) {
	out, err := scanAnswerWait(s.db.QueryRowContext(ctx, taskAnswerWaitSQL, ref.GoalID, ref.ID))
	if errors.Is(err, sql.ErrNoRows) {
		return AnswerWait{}, nil
	}
	return out, err
}

var answerWaitInputSQL = `WITH waiting AS (` + taskAnswerWaitSQL + `)
 SELECT COALESCE(MIN(i.id),0) FROM task_inputs i, waiting w
 WHERE i.goal_id=?1 AND i.task_id=?2 AND i.kind='human_answer'
 AND i.delivered_run IS NULL AND i.source_question=w.question_id`

func (s *Store) AnswerWaitInput(ctx context.Context, ref graph.TaskRef) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, answerWaitInputSQL, ref.GoalID, ref.ID).Scan(&id)
	return id, err
}
