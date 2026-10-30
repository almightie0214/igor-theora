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

type attemptAnswer struct {
	Question    int64 `json:"question"`
	SourceEvent int64 `json:"source_event"`
	AdvisorRun  int64 `json:"advisor_run"`
}

func (s *Store) LatestAttemptAdvice(ctx context.Context, ref graph.TaskRef, sourceID int64) (out Event, err error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer rollback(tx, &err)
	source, err := attemptAdviceSource(ctx, tx, ref, sourceID)
	if err != nil {
		return out, err
	}
	var text string
	err = tx.QueryRowContext(ctx, `SELECT seq,at,payload FROM events WHERE run_id=? AND kind='note'
 AND json_type(payload,'$.attempt_advice') IS NOT NULL ORDER BY seq DESC LIMIT 1`, sourceID).Scan(&out.Seq, &text, &out.Payload)
	if err != nil {
		return out, err
	}
	if err = checkAttemptAdvice(source, out.Payload); err != nil {
		return out, err
	}
	if err = checkAttemptAnswer(ctx, tx, source, out.Payload); err != nil {
		return out, err
	}
	out.RunID, out.Kind = sourceID, "note"
	out.At, err = time.Parse(time.RFC3339, text)
	return out, err
}

// The answer remains queued for the next real implementation; this only links judgment.
func (s *Store) ContinueAttemptAdvice(ctx context.Context, ref graph.TaskRef, sourceID, childID, generation int64, at time.Time) (out Event, err error) {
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
	body, link, _, err := attemptHumanAnswer(ctx, tx, source, childID)
	if err != nil {
		return out, err
	}
	var text string
	err = tx.QueryRowContext(ctx, `SELECT seq,at,payload FROM events WHERE run_id=? AND kind='note'
 AND payload->>'$.attempt_answer.advisor_run'=? ORDER BY seq LIMIT 1`, sourceID, childID).Scan(&out.Seq, &text, &out.Payload)
	if err == nil {
		if err = checkAttemptAnswer(ctx, tx, source, out.Payload); err != nil {
			return out, err
		}
		out.RunID, out.Kind = sourceID, "note"
		out.At, err = time.Parse(time.RFC3339, text)
		return out, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	identity, err := attemptAdviceIdentity(ctx, tx, source)
	if err != nil {
		return out, err
	}
	var selected bool
	if err := tx.QueryRowContext(ctx, `SELECT execution_selected=1 AND status='running' FROM tasks WHERE goal_id=? AND id=?`, ref.GoalID, ref.ID).Scan(&selected); err != nil {
		return out, err
	}
	if !selected || identity.CommandGeneration != generation {
		return out, fmt.Errorf("failure answer admission changed")
	}
	if err = checkFailureSource(ctx, tx, sourceID, body); err != nil {
		return out, err
	}
	out, err = appendAttemptAdvice(ctx, tx, sourceID, attemptAdviceNote{Advice: identity, Answer: &link}, at)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

// Every step must point backwards to its actual request, so forged cycles cannot
// make validation recurse and historical results remain readable after application.
func checkAttemptAnswer(ctx context.Context, tx *sql.Tx, source Run, payload string) error {
	var upper int64
	if err := tx.QueryRowContext(ctx, `SELECT seq FROM events WHERE run_id=? AND kind='note' AND payload=? ORDER BY seq LIMIT 1`, source.ID, payload).Scan(&upper); err != nil {
		return err
	}
	for {
		var note struct {
			Advice attemptAdvice   `json:"attempt_advice"`
			Answer json.RawMessage `json:"attempt_answer"`
		}
		if err := json.Unmarshal([]byte(payload), &note); err != nil {
			return err
		}
		if len(note.Answer) == 0 {
			return nil
		}
		var answer *attemptAnswer
		if err := json.Unmarshal(note.Answer, &answer); err != nil {
			return err
		}
		if answer == nil {
			return fmt.Errorf("failure follow-up requires an answer identity")
		}
		body, link, request, err := attemptHumanAnswer(ctx, tx, source, answer.AdvisorRun)
		if err != nil {
			return err
		}
		if link != *answer || request >= upper || link.SourceEvent >= upper {
			return fmt.Errorf("failure follow-up does not match its preceding human answer")
		}
		var prior struct {
			Advice attemptAdvice `json:"attempt_advice"`
		}
		if err := json.Unmarshal([]byte(body), &prior); err != nil {
			return err
		}
		prior.Advice.DefinitionHash, prior.Advice.CommandGeneration = note.Advice.DefinitionHash, note.Advice.CommandGeneration
		if prior.Advice != note.Advice {
			return fmt.Errorf("failure follow-up changed source identity")
		}
		payload, upper = body, request
	}
}

func attemptHumanAnswer(ctx context.Context, tx *sql.Tx, source Run, childID int64) (body string, link attemptAnswer, request int64, err error) {
	var result string
	err = tx.QueryRowContext(ctx, `SELECT e.payload->>'$.advisor_request.body',e.payload->>'$.advisor_request.id',r.result
 FROM runs r JOIN events e ON e.run_id=r.id WHERE r.id=? AND r.parent_run=?
 AND r.goal_id=? AND r.task_id=? AND r.attempt=? AND r.round=? AND r.stage='advisor' AND r.status='succeeded'
 AND e.kind='note' AND e.payload->>'$.advisor_request.kind'='failure' ORDER BY e.seq LIMIT 1`, childID, source.ID, LanesGoal, LanesTask, source.Attempt, source.Round).Scan(&body, &request, &result)
	if err != nil {
		return
	}
	if err = checkAttemptAdvice(source, body); err != nil {
		return
	}
	var original string
	err = tx.QueryRowContext(ctx, `SELECT payload FROM events WHERE seq=? AND run_id=? AND kind='note'`, request, source.ID).Scan(&original)
	if err != nil {
		return
	}
	if original != body {
		err = fmt.Errorf("human failure request differs from source event")
		return
	}
	var value advisorValue
	if err = json.Unmarshal([]byte(result), &value); err != nil {
		return
	}
	if err = value.check(request, "failure", "succeeded"); err != nil {
		return
	}
	if value.Verdict != "human" {
		err = fmt.Errorf("follow-up requires a human failure choice")
		return
	}
	link.AdvisorRun = childID
	var userRequest sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT q.seq,i.source_event,
 (SELECT t.request_id FROM events a JOIN design_turns t ON t.id=a.payload->>'$.task_chat_answer.turn'
 WHERE a.seq=i.source_event AND json_type(a.payload,'$.task_chat_answer')='object')
 FROM events q JOIN task_inputs i ON i.source_question=q.seq
 WHERE q.run_id=? AND q.kind='note' AND json(q.payload->'$.human_question')=json(?)
 AND q.seq>? AND i.goal_id=? AND i.task_id=? AND i.kind='human_answer'
 AND EXISTS(SELECT 1 FROM events a WHERE a.seq=i.source_event AND a.run_id=i.source_run AND a.kind='note'
 AND a.seq>q.seq AND a.at=i.created_at AND (
 (json_type(a.payload,'$.operator_message')='object' AND a.payload->>'$.operator_message.text'=i.body
 AND EXISTS(SELECT 1 FROM (`+runTaskSQL("a.run_id")+`) owner WHERE owner.goal_id=i.goal_id AND owner.task_id=i.task_id))
 OR (json_type(a.payload,'$.task_chat_answer')='object' AND a.payload->>'$.task_chat_answer.question'=q.seq
 AND a.payload->>'$.task_chat_answer.run'=a.run_id AND a.payload->>'$.task_chat_answer.text'=i.body
 AND EXISTS(SELECT 1 FROM design_chats c JOIN design_turns t ON t.chat_id=c.id JOIN runs writer ON writer.id=t.run_id
 WHERE c.id=a.payload->>'$.task_chat_answer.chat' AND t.id=a.payload->>'$.task_chat_answer.turn'
 AND writer.stage='design' AND writer.goal_id=? AND writer.task_id=?
 AND t.run_id=a.run_id AND t.kind IN ('','answer') AND c.task_goal_id=i.goal_id AND c.task_id=i.task_id
 AND (t.kind='' OR EXISTS(SELECT 1 FROM design_turns chosen WHERE chosen.id=t.source_turn_id
 AND chosen.chat_id=c.id AND chosen.decision IS NOT NULL))))))
 ORDER BY i.id LIMIT 1`, childID, result, request, source.GoalID, source.TaskID, DesignGoal, DesignTask).Scan(&link.Question, &link.SourceEvent, &userRequest)
	if err == nil && userRequest.Valid {
		err = checkDesignUserRequest(userRequest.String)
	}
	return
}
