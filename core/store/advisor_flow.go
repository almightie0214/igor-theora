package store

import (
	"context"
	"fmt"
	"strings"
	"time"
)

func (s *Store) RecordAdvisorQuestion(ctx context.Context, runID int64, callID, question, contextText string, at time.Time) (Event, error) {
	return s.RecordDecisionQuestion(ctx, runID, callID, question, contextText, 0, at)
}

func (s *Store) RecordDecisionQuestion(ctx context.Context, runID int64, callID, question, contextText string, sourceDecision int64, at time.Time) (out Event, err error) {
	if strings.TrimSpace(callID) == "" || strings.TrimSpace(question) == "" {
		return out, &DecisionInputError{Reason: "advisor question requires call_id and question"}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer rollback(tx, &err)
	var stage string
	var parent int64
	if err = tx.QueryRowContext(ctx, `SELECT stage,COALESCE(parent_run,0) FROM runs WHERE id=?`, runID).Scan(&stage, &parent); err != nil {
		return out, decisionReadError(err, "advisor question run does not exist")
	}
	if stage != "implement" || parent != 0 {
		return out, &DecisionInputError{Reason: "advisor question requires a parent implement run"}
	}
	if err = decisionSource(ctx, tx, sourceDecision, runID); err != nil {
		return out, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO advisor_questions(run_id,call_id,question,context,source_decision,at) VALUES(?,?,?,?,NULLIF(?,0),?) ON CONFLICT(run_id,call_id) DO NOTHING`, runID, callID, question, contextText, sourceDecision, timestamp(at)); err != nil {
		return out, err
	}
	var oldQuestion, oldContext string
	var oldSource int64
	if err = tx.QueryRowContext(ctx, `SELECT question,context,COALESCE(source_decision,0) FROM advisor_questions WHERE run_id=? AND call_id=?`, runID, callID).Scan(&oldQuestion, &oldContext, &oldSource); err != nil {
		return out, err
	}
	if oldQuestion != question || oldContext != contextText || oldSource != sourceDecision {
		return out, &DecisionInputError{Reason: "advisor question call_id already has different content"}
	}
	var storedAt string
	if err = tx.QueryRowContext(ctx, `SELECT id,run_id,at,'question',`+advisorQuestionPayload+` FROM advisor_questions q WHERE run_id=? AND call_id=?`, runID, callID).Scan(&out.Seq, &out.RunID, &storedAt, &out.Kind, &out.Payload); err != nil {
		return out, err
	}
	out.At, err = time.Parse(time.RFC3339, storedAt)
	if err != nil {
		return Event{}, err
	}
	return out, tx.Commit()
}

const advisorQuestionPayload = `json_patch(json_object('advisor_question',q.question,'advisor_call_id',q.call_id,'context',q.context),CASE WHEN q.source_decision IS NULL THEN '{}' ELSE json_object('source_decision',q.source_decision) END)`

// Payload is a request projection, never an events note.
const advisorDecisionPayload = `json_object('decision',json_patch(json_object('run_id',d.run_id,'goal',d.goal_id,'task',d.task_id,'call_id',d.call_id,'situation',d.situation,'choice',d.choice,'reason',d.reason,'attempt',r.attempt,'round',r.round,'lane',json(CASE WHEN r.parent_run IS NULL THEN 'false' ELSE 'true' END),'paths',json(d.paths)),json_patch(CASE WHEN d.source_decision IS NULL THEN '{}' ELSE json_object('source_decision',d.source_decision) END,CASE WHEN d.source_input IS NULL THEN '{}' ELSE json_object('source_input',d.source_input) END)))`

func advisorSourcesSQL() string {
	return humanExecutionSQL(runTaskSQL("?1")) + `SELECT a.id,a.run_id,a.at,a.kind,a.payload
 FROM execution_runs current JOIN execution_runs source
 ON source.goal_id=current.goal_id AND source.task_id=current.task_id
 JOIN run_owners owner ON owner.id=source.id
 CROSS JOIN (
 SELECT d.id,d.run_id,d.at,'decision' AS kind,` + advisorDecisionPayload + ` AS payload FROM decisions d JOIN runs r ON r.id=d.run_id
 UNION ALL SELECT q.id,q.run_id,q.at,'question',` + advisorQuestionPayload + ` FROM advisor_questions q
 ) a ON a.run_id=source.id
 WHERE current.id=?1 AND current.stage='implement' AND source.stage='implement'
 AND (source.id=current.id OR (current.parent_run IS NULL AND owner.owner_id<current.id))
 ORDER BY a.run_id,a.at,a.id,a.kind`
}

func (s *Store) AdvisorSources(ctx context.Context, runID int64) ([]Event, error) {
	rows, err := s.db.QueryContext(ctx, advisorSourcesSQL(), runID)
	if err != nil {
		return nil, fmt.Errorf("query advisor sources: %w", err)
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var e Event
		var at string
		if err := rows.Scan(&e.Seq, &e.RunID, &at, &e.Kind, &e.Payload); err != nil {
			return nil, err
		}
		e.At, err = time.Parse(time.RFC3339, at)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// AdvisorHistory reads the domain sources of one run, including retired and answered questions.
func (s *Store) AdvisorHistory(ctx context.Context, runID int64) ([]Event, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT q.id,q.run_id,q.at,'question',`+advisorQuestionPayload+` FROM advisor_questions q WHERE q.run_id=?1
 UNION ALL SELECT a.run_id,a.run_id,r.started_at,'request',json_object('advisor_request',json_object('id',COALESCE(a.decision_id,a.question_id,a.advice_run),'kind',CASE WHEN a.decision_id IS NOT NULL THEN 'decision' WHEN a.question_id IS NOT NULL THEN 'question' ELSE 'failure' END)) FROM advisor_requests a JOIN runs r ON r.id=a.run_id WHERE a.run_id=?1
 UNION ALL SELECT h.id,h.advisor_run,h.at,'human_question',json_object('human_question',json(r.result)) FROM human_questions h JOIN runs r ON r.id=h.advisor_run WHERE h.advisor_run=?1`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var e Event
		var at string
		if err := rows.Scan(&e.Seq, &e.RunID, &at, &e.Kind, &e.Payload); err != nil {
			return nil, err
		}
		e.At, err = time.Parse(time.RFC3339, at)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
