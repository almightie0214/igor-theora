package store

import (
	"context"
	"database/sql"
	"encoding/json"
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

const failureHumanQuestionSQL = `SELECT q.seq FROM runs child JOIN events q ON q.run_id=child.id AND q.kind='note'
 JOIN events request ON request.run_id=child.id AND request.kind='note'
 WHERE child.parent_run=r.id AND child.stage='advisor' AND child.status='succeeded'
 AND json_type(q.payload,'$.human_question')='object'
 AND request.payload->>'$.advisor_request.kind'='failure'
 AND request.payload->>'$.advisor_request.id'=(SELECT MAX(seq) FROM events WHERE run_id=r.id AND kind='note'
 AND json_type(payload,'$.attempt_advice')='object')
 AND NOT EXISTS(SELECT 1 FROM events applied WHERE applied.run_id=r.id AND applied.kind='note'
 AND json_type(applied.payload,'$.attempt_applied') IS NOT NULL)`

// Failure parents wait only for the question belonging to their current choice.
const taskInputWaitScope = `(r.stage='implement' AND NOT EXISTS(SELECT 1 FROM events advice WHERE advice.run_id=r.id
 AND advice.kind='note' AND json_type(advice.payload,'$.attempt_advice') IS NOT NULL)
 OR i.kind='human_answer' AND i.source_question IN (` + failureHumanQuestionSQL + `))`

func humanQuestionQuery() string {
	return humanQuestionsSQL(runTaskSQL("?1")) + `SELECT q.seq FROM runs r CROSS JOIN human_questions q
 WHERE r.id=?1 AND r.id IN (SELECT id FROM execution_runs)
 AND (r.stage='implement' AND NOT EXISTS(SELECT 1 FROM events advice WHERE advice.run_id=r.id
 AND advice.kind='note' AND json_type(advice.payload,'$.attempt_advice') IS NOT NULL)
 OR q.seq IN (` + failureHumanQuestionSQL + `)) ORDER BY q.seq LIMIT 1`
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
 AND `+taskInputWaitScope+`
 AND EXISTS(SELECT 1 FROM run_control WHERE id=1 AND task_inputs_active=1))`, runID).Scan(&pending); err != nil {
		return out, err
	}
	if pending {
		return out, nil
	}
	if err = tx.QueryRowContext(ctx, humanQuestionQuery(), runID).Scan(&out.ID); err != nil {
		return out, fmt.Errorf("find unanswered human question: %w", err)
	}
	var payload string
	err = tx.QueryRowContext(ctx, answerWaitPriorSQL, runID, out.ID).Scan(&payload)
	if err == nil {
		out, err = decodeAnswerWait(payload)
	} else if errors.Is(err, sql.ErrNoRows) {
		out.StartedAt, out.Deadline = at.UTC(), at.Add(duration).UTC()
		err = nil
	}
	if err != nil {
		return AnswerWait{}, err
	}
	data, err := json.Marshal(map[string]AnswerWait{"answer_wait": out})
	if err != nil {
		return AnswerWait{}, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO events(run_id,at,kind,payload) VALUES(?,?,'note',?)`, runID, timestamp(at), string(data)); err != nil {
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
		var body string
		if err := tx.QueryRowContext(ctx, `SELECT payload FROM events WHERE run_id=? AND kind='note'
 AND json_type(payload,'$.attempt_advice') IS NOT NULL ORDER BY seq DESC LIMIT 1`, runID).Scan(&body); err != nil {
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
 AND EXISTS(SELECT 1 FROM events e WHERE e.run_id=r.id AND e.kind='note' AND json_type(e.payload,'$.attempt_advice')='object'))
 AND t.status='running' AND r.attempt=t.attempt
 AND NOT EXISTS(SELECT 1 FROM events applied WHERE applied.run_id=r.id AND applied.kind='note'
 AND json_type(applied.payload,'$.attempt_applied') IS NOT NULL)`

var answerWaitPriorSQL = humanExecutionSQL(runTaskSQL("?1")) + `SELECT e.payload
 FROM execution_runs owner JOIN execution_runs r ON r.attempt=owner.attempt
 CROSS JOIN events e ON e.run_id=r.id AND e.kind='note'
 WHERE owner.id=?1
 AND CASE WHEN json_valid(e.payload) THEN e.payload->>'$.answer_wait.id' END=?2
 ORDER BY e.seq LIMIT 1`

var taskAnswerWaitSQL = humanExecutionSQL(humanTaskSQL) + `SELECT e.payload
 FROM execution_runs r CROSS JOIN events e ON e.run_id=r.id AND e.kind='note'
 WHERE CASE WHEN json_valid(e.payload) THEN json_type(e.payload,'$.answer_wait') END='object'
 AND NOT EXISTS(SELECT 1 FROM execution_runs n CROSS JOIN events next ON next.run_id=n.id AND next.kind='model_request'
 WHERE n.attempt=r.attempt AND n.stage='implement'
 AND next.seq>e.seq AND json_valid(next.payload)
 AND COALESCE(next.payload->>'$.Refresh',0)=0 AND next.payload->'$.OutputSchema' IS NULL)
 ORDER BY e.seq DESC LIMIT 1`

func decodeAnswerWait(payload string) (AnswerWait, error) {
	var note struct {
		Wait AnswerWait `json:"answer_wait"`
	}
	if err := json.Unmarshal([]byte(payload), &note); err != nil {
		return AnswerWait{}, fmt.Errorf("decode answer wait: %w", err)
	}
	if note.Wait.ID <= 0 || note.Wait.StartedAt.IsZero() || !note.Wait.Deadline.After(note.Wait.StartedAt) {
		return AnswerWait{}, fmt.Errorf("invalid answer wait record")
	}
	return note.Wait, nil
}

func (s *Store) TaskAnswerWait(ctx context.Context, ref graph.TaskRef) (AnswerWait, error) {
	var payload string
	err := s.db.QueryRowContext(ctx, taskAnswerWaitSQL, ref.GoalID, ref.ID).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return AnswerWait{}, nil
	}
	if err != nil {
		return AnswerWait{}, err
	}
	return decodeAnswerWait(payload)
}

var answerWaitInputSQL = `WITH waiting AS (` + taskAnswerWaitSQL + `), answer_inputs AS (
 SELECT i.id FROM task_inputs i, waiting w WHERE i.goal_id=?1 AND i.task_id=?2 AND i.kind='human_answer'
 AND i.delivered_run IS NULL AND i.source_question=w.payload->>'$.answer_wait.id'
 UNION ALL SELECT id FROM (` + storedQuestionInputSQL + `))
 SELECT COALESCE(MIN(id),0) FROM answer_inputs`

func (s *Store) AnswerWaitInput(ctx context.Context, ref graph.TaskRef) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, answerWaitInputSQL, ref.GoalID, ref.ID).Scan(&id)
	return id, err
}
