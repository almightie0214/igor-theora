package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func (s *Store) LatestAttemptAdvice(ctx context.Context, ref graph.TaskRef, sourceID int64) (out AttemptAdvice, err error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer rollback(tx, &err)
	source, err := attemptAdviceSource(ctx, tx, ref, sourceID)
	if err != nil {
		return out, err
	}
	out, err = readAttemptAdvice(ctx, tx, source)
	if err != nil {
		return out, err
	}
	body, err := json.Marshal(out)
	if err == nil {
		err = checkFailureSource(ctx, tx, sourceID, string(body))
	}
	return out, err
}

// The answer remains queued for the next real implementation; this only links judgment.
func (s *Store) ContinueAttemptAdvice(ctx context.Context, ref graph.TaskRef, sourceID, childID, generation int64, at time.Time) (out AttemptAdvice, err error) {
	if at.IsZero() {
		return out, fmt.Errorf("failure follow-up requires time")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer rollback(tx, &err)
	source, err := attemptAdviceSource(ctx, tx, ref, sourceID)
	if err != nil {
		return out, err
	}
	body, input, err := attemptHumanAnswer(ctx, tx, source, childID)
	if err != nil {
		return out, err
	}
	out, err = readAttemptAdvice(ctx, tx, source)
	if err != nil {
		return out, err
	}
	if err := checkFailureSource(ctx, tx, sourceID, body); err != nil {
		return out, err
	}
	if out.AnswerInput == input {
		return out, nil
	}
	identity, err := attemptAdviceAdmission(ctx, tx, source, generation)
	if err != nil {
		return out, err
	}
	if input <= out.AnswerInput {
		return out, fmt.Errorf("failure answer moved backwards")
	}
	identity.AnswerInput = input
	out, err = appendAttemptAdvice(ctx, tx, identity, at)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

// Answers are linked by durable input and question identities. The preceding
// judgment's decision retains its submitted snapshot, including earlier answers.
func checkAttemptAnswer(ctx context.Context, tx *sql.Tx, source Run, payload string) error {
	for {
		var advice AttemptAdvice
		if err := json.Unmarshal([]byte(payload), &advice); err != nil {
			return err
		}
		if advice.AnswerInput == 0 {
			return nil
		}
		var child int64
		if err := tx.QueryRowContext(ctx, `SELECT q.advisor_run FROM task_inputs i JOIN human_questions q ON q.id=i.source_question WHERE i.id=?`, advice.AnswerInput).Scan(&child); err != nil {
			return err
		}
		body, input, err := attemptHumanAnswer(ctx, tx, source, child)
		if err != nil {
			return err
		}
		var prior AttemptAdvice
		if err := json.Unmarshal([]byte(body), &prior); err != nil {
			return err
		}
		if input != advice.AnswerInput || prior.AnswerInput >= input {
			return fmt.Errorf("failure follow-up does not match its preceding human answer")
		}
		payload = body
	}
}

func attemptHumanAnswer(ctx context.Context, tx *sql.Tx, source Run, childID int64) (body string, input int64, err error) {
	var result string
	err = tx.QueryRowContext(ctx, `SELECT d.situation,r.result
 FROM runs r JOIN advisor_requests ar ON ar.run_id=r.id JOIN decisions d ON d.run_id=r.id
 WHERE r.id=? AND r.parent_run=? AND r.goal_id=? AND r.task_id=? AND r.attempt=? AND r.round=?
 AND r.stage='advisor' AND r.status='succeeded' AND ar.advice_run=?`, childID, source.ID, LanesGoal, LanesTask, source.Attempt, source.Round, source.ID).Scan(&body, &result)
	if err != nil {
		return
	}
	if err = checkAttemptAdvice(source, body); err != nil {
		return
	}
	var value advisorValue
	if err = json.Unmarshal([]byte(result), &value); err != nil {
		return
	}
	if err = value.check(source.ID, "failure", "succeeded"); err != nil {
		return
	}
	if value.Verdict != "human" {
		err = fmt.Errorf("follow-up requires a human failure choice")
		return
	}
	var userRequest sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT i.id,t.request_id FROM human_questions q JOIN task_inputs i ON i.source_question=q.id
 LEFT JOIN design_turns t ON t.id=i.source_turn
 WHERE q.advisor_run=? AND i.goal_id=? AND i.task_id=? AND i.kind='human_answer'
 AND (i.source_turn IS NULL AND EXISTS(SELECT 1 FROM (`+runTaskSQL("i.source_run")+`) owner WHERE owner.goal_id=i.goal_id AND owner.task_id=i.task_id)
 OR EXISTS(SELECT 1 FROM design_chats c JOIN runs writer ON writer.id=t.run_id
 WHERE c.id=t.chat_id AND c.task_goal_id=i.goal_id AND c.task_id=i.task_id
 AND writer.stage='design' AND writer.goal_id=? AND writer.task_id=? AND t.kind IN ('','answer')
 AND (t.kind='' OR EXISTS(SELECT 1 FROM design_turns chosen WHERE chosen.id=t.source_turn_id AND chosen.chat_id=c.id AND chosen.decision IS NOT NULL))))
 ORDER BY i.id LIMIT 1`, childID, source.GoalID, source.TaskID, DesignGoal, DesignTask).Scan(&input, &userRequest)
	if err == nil && userRequest.Valid {
		err = checkDesignUserRequest(userRequest.String)
	}
	return
}
