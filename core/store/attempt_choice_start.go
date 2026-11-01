package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

// A newly admitted job can replace stale authority, never an already running judgment.
func (s *Store) StartAttemptAdvice(ctx context.Context, ref graph.TaskRef, sourceID, generation int64, at time.Time) (out AttemptAdvice, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer rollback(tx, &err)
	source, err := attemptAdviceSource(ctx, tx, ref, sourceID)
	if err != nil {
		return out, err
	}
	identity, err := attemptAdviceAdmission(ctx, tx, source, generation)
	if err != nil {
		return out, err
	}
	out, err = readAttemptAdvice(ctx, tx, source)
	if err != nil {
		return out, err
	}
	body, err := attemptAdviceBody(ctx, tx, source)
	if err != nil {
		return out, err
	}
	if err := checkFailureSource(ctx, tx, sourceID, body); err != nil {
		return out, err
	}
	var human bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM runs r JOIN advisor_requests a ON a.run_id=r.id
 WHERE r.parent_run=? AND r.stage='advisor' AND r.status='succeeded' AND r.result->>'$.verdict'='human'
 AND a.advice_run=r.parent_run AND r.id>COALESCE((SELECT q.advisor_run FROM task_inputs i JOIN human_questions q ON q.id=i.source_question WHERE i.id=?),0))`, sourceID, out.AnswerInput).Scan(&human); err != nil {
		return out, err
	}
	if human || identity.CommandGeneration == out.CommandGeneration {
		return out, nil
	}
	if identity.CommandGeneration < out.CommandGeneration {
		return out, fmt.Errorf("failure admission generation moved backwards")
	}
	identity.AnswerInput = out.AnswerInput
	out, err = appendAttemptAdvice(ctx, tx, identity, at)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func appendAttemptAdvice(ctx context.Context, tx *sql.Tx, advice AttemptAdvice, at time.Time) (AttemptAdvice, error) {
	advice.At = at.UTC().Truncate(time.Second)
	result, err := tx.ExecContext(ctx, `UPDATE attempt_advice SET definition_hash=?,command_generation=?,answer_input=NULLIF(?,0),at=? WHERE run_id=?`, advice.DefinitionHash, advice.CommandGeneration, advice.AnswerInput, timestamp(at), advice.SourceRun)
	return advice, affected(result, err, "update attempt advice")
}
