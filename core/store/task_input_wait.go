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

func humanQuestionQuery() string {
	return attributedRunsSQL("r.id,r.attempt,r.stage") + `SELECT q.seq FROM events q
 JOIN attributed_runs child ON child.id=q.run_id AND child.stage='advisor'
 JOIN attributed_runs owner ON owner.goal_id=child.goal_id AND owner.task_id=child.task_id AND owner.attempt=child.attempt
 JOIN tasks t ON t.goal_id=owner.goal_id AND t.id=owner.task_id AND t.attempt=owner.attempt
 WHERE owner.id=? AND owner.stage='implement' AND q.kind='note'
 AND CASE WHEN json_valid(q.payload) THEN json_type(q.payload,'$.human_question') END='object'
 AND NOT EXISTS(SELECT 1 FROM task_inputs i WHERE i.goal_id=t.goal_id AND i.task_id=t.id
 AND i.kind='human_answer' AND i.source_question=q.seq) ORDER BY q.seq LIMIT 1`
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
	var current bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM runs r JOIN tasks t ON t.goal_id=r.goal_id AND t.id=r.task_id
 WHERE r.id=? AND r.stage='implement' AND r.status='running' AND t.status='running' AND r.attempt=t.attempt)`, runID).Scan(&current); err != nil {
		return out, err
	}
	if !current {
		return out, fmt.Errorf("answer wait requires a current running implementation")
	}
	var pending bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM task_inputs i JOIN runs r
 ON i.goal_id=r.goal_id AND i.task_id=r.task_id WHERE r.id=? AND i.delivered_run IS NULL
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
	err = tx.QueryRowContext(ctx, `SELECT e.payload FROM events e JOIN runs r ON r.id=e.run_id JOIN runs owner ON owner.id=?
 WHERE r.goal_id=owner.goal_id AND r.task_id=owner.task_id AND r.attempt=owner.attempt AND r.stage='implement'
 AND e.kind='note' AND CASE WHEN json_valid(e.payload) THEN e.payload->>'$.answer_wait.id' END=? ORDER BY e.seq LIMIT 1`, runID, out.ID).Scan(&payload)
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

const taskAnswerWaitSQL = `SELECT e.payload FROM events e JOIN runs r ON r.id=e.run_id
 JOIN tasks t ON t.goal_id=r.goal_id AND t.id=r.task_id AND t.attempt=r.attempt
 WHERE t.goal_id=? AND t.id=? AND r.stage='implement' AND e.kind='note'
 AND CASE WHEN json_valid(e.payload) THEN json_type(e.payload,'$.answer_wait') END='object'
 AND NOT EXISTS(SELECT 1 FROM events next JOIN runs n ON n.id=next.run_id
 WHERE n.goal_id=r.goal_id AND n.task_id=r.task_id AND n.attempt=r.attempt AND n.stage='implement'
 AND next.seq>e.seq AND next.kind='model_request' AND json_valid(next.payload)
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

func (s *Store) AnswerWaitInput(ctx context.Context, ref graph.TaskRef) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, `WITH waiting AS (`+taskAnswerWaitSQL+`) SELECT COALESCE(MIN(i.id),0)
 FROM task_inputs i, waiting w WHERE i.goal_id=? AND i.task_id=? AND i.kind='human_answer'
 AND i.delivered_run IS NULL AND i.source_question=w.payload->>'$.answer_wait.id'`, ref.GoalID, ref.ID, ref.GoalID, ref.ID).Scan(&id)
	return id, err
}
