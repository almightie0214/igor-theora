package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

// A Flow receipt can authorize continuing a submitted-but-unfinished response.
// This Studio projection binds that decision to one actual worker invocation;
// neither the worker output nor arbitrary completed HTTP permits continuation.
func (s *Store) recordTokenContinuation(ctx context.Context, c LoopCommand, result *LoopResult, a budgetplan.Allocation) error {
	if result.Output == nil || a.SourceRun != string(c.Run) || a.Submission != result.Progress.Invocation {
		return nil
	}
	if a.Decision != "advancing" && a.Decision != "repeated_error" {
		return nil
	}
	return s.loopTransaction(ctx, func(tx *sql.Tx) error {
		if err := checkLoopFence(ctx, tx, c.Run, c.Claim, c.cursor); err != nil {
			return err
		}
		var raw []byte
		if err := tx.QueryRowContext(ctx, `SELECT request FROM studio_token_assessments WHERE event=? AND run_id=?`, a.Event, c.Run).Scan(&raw); err != nil {
			return err
		}
		var request budgetplan.Request
		if err := json.Unmarshal(raw, &request); err != nil {
			return err
		}
		if !request.Observation.Submitted || len(request.Observation.Samples) == 0 {
			return ErrConflict
		}
		last := request.Observation.Samples[len(request.Observation.Samples)-1].Invocation
		if last != a.Submission || a.Position != request.Allocation.Position+1 {
			return ErrConflict
		}
		raw, _ = json.Marshal(a)
		var previous []byte
		err := tx.QueryRowContext(ctx, `SELECT receipt FROM studio_token_continuations WHERE run_id=? AND invocation=?`, c.Run, a.Submission).Scan(&previous)
		if err == nil {
			if string(previous) != string(raw) {
				return ErrConflict
			}
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO studio_token_continuations VALUES(?,?,?,?)`, c.Run, a.Submission, a.Event, raw)
		return err
	})
}

func (s *Store) tokenContinuation(ctx context.Context, run AgentRunID, invocation string) (out budgetplan.Allocation, found bool, err error) {
	var raw []byte
	err = s.db.QueryRowContext(ctx, `SELECT receipt FROM studio_token_continuations WHERE run_id=? AND invocation=?`, run, invocation).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	if err != nil {
		return out, false, err
	}
	err = json.Unmarshal(raw, &out)
	return out, err == nil, err
}

func (s *Store) authorizeDialogueContinuation(ctx context.Context, run AgentRunID, invocation string, terminal InvocationTerminal) error {
	if terminal.Effect != "ended" {
		return ErrConflict
	}
	if terminal.Reason == "tool_calls" {
		return nil
	}
	if terminal.Reason != "completed" {
		return ErrConflict
	}
	_, continued, err := s.tokenContinuation(ctx, run, invocation)
	if err != nil {
		return err
	}
	if !continued {
		return ErrConflict
	}
	return nil
}

func (e *AgentExecutor) checkSubmittedTokens(ctx context.Context, c LoopCommand, input *InvocationRequest, r *LoopResult) (bool, error) {
	// Replay an already accepted continuation before comparing the aggregate meter:
	// later durable worker responses may already have charged that same account.
	prior, found, err := e.store.tokenContinuation(ctx, c.Run, r.Progress.Invocation)
	if err != nil {
		return false, err
	}
	if found {
		if err := e.store.appendWorkBudgetCorrection(ctx, c.Run, input, prior); err != nil {
			return false, err
		}
		r.Output, r.Outcome = nil, "interrupted"
		return false, nil
	}
	stopped, err := e.currentTokenAssessment(ctx, c, input, r)
	if err != nil {
		r.Outcome = "interrupted"
		return false, err
	}
	if stopped {
		if r.Budget.Reason == "token_supervision_complete" {
			r.Outcome = "completed"
		} else {
			r.Output = nil
		}
		return true, nil
	}
	_, continued, err := e.store.tokenContinuation(ctx, c.Run, r.Progress.Invocation)
	if err != nil {
		r.Outcome = "interrupted"
		return false, err
	}
	if continued {
		r.Output, r.Outcome = nil, "interrupted"
		return false, nil
	}
	r.Outcome = "completed"
	return true, nil
}
