package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

type tokenFormatError struct{ cause error }

func (e *tokenFormatError) Error() string { return e.cause.Error() }

var errTokenAttemptBudget = errors.New("supervisor invocation resource budget exhausted")

const tokenAssessmentShape = `The response is one JSON object, without markdown or extra fields. Types are exact: Request, State, Correction, Plan, Recovery, MarginBasis, Assumptions, Confidence are strings (use "" for an absent string, never null or an array). Evidence and Completed are arrays of strings (never objects). Remaining is an array of objects with Work and Basis strings, Calls/InputPerCall/OutputPerCall nonnegative integers, and Samples an array of strings. Margin is a nonnegative integer. Example shape only; use the actual request ID and grounded estimates: {"Request":"exact request ID","State":"advancing","Evidence":["source reference and observation"],"Completed":[],"Correction":"","Plan":"remaining work plan","Recovery":"","Remaining":[{"Work":"unfinished activity","Basis":"evidence-based estimate","Calls":1,"InputPerCall":1000,"OutputPerCall":300,"Samples":[]}],"Margin":100,"MarginBasis":"uncertainty rationale","Assumptions":"estimate assumptions","Confidence":"estimate confidence"}. Keep complete/recovery_required Remaining empty and Margin zero.`

// A format retry belongs to the same frozen assessment. It is a new, durably
// identified invocation, never permission to resend an unanswered HTTP intent.
func (e *AgentExecutor) correctTokenAssessment(ctx context.Context, c LoopCommand, http *CodexExecutor, request budgetplan.Request) (budgetplan.Assessment, error) {
	id := "supervisor-" + request.ID
	var latest string
	err := e.store.db.QueryRowContext(ctx, `SELECT invocation FROM studio_token_corrections WHERE event=? ORDER BY rowid DESC LIMIT 1`, request.ID).Scan(&latest)
	if err == nil {
		id = latest
	} else if !errors.Is(err, sql.ErrNoRows) {
		return budgetplan.Assessment{}, err
	}
	for {
		if err := ctx.Err(); err != nil {
			return budgetplan.Assessment{}, err
		}
		out, err := e.tokenAssessmentAttempt(ctx, c, http, request, id)
		var invalid *tokenFormatError
		if !errors.As(err, &invalid) {
			return out, err
		}
		id, err = e.store.prepareTokenCorrection(ctx, c, request.ID, id)
		if err != nil {
			return out, err
		}
	}
}

// The owner rechecks the original settled response before recording the next
// attempt. A caller's error string or an unended response grants no authority.
func (s *Store) prepareTokenCorrection(ctx context.Context, c LoopCommand, event, previous string) (id string, err error) {
	err = s.loopTransaction(ctx, func(tx *sql.Tx) error {
		if err := checkLoopFence(ctx, tx, c.Run, c.Claim, c.cursor); err != nil {
			return err
		}
		var raw []byte
		if err := tx.QueryRowContext(ctx, `SELECT h.evidence FROM studio_token_invocations a JOIN studio_selections s ON s.invocation=a.invocation AND s.run_id=a.run_id JOIN studio_http_intents i ON i.selection=s.id JOIN studio_http_responses h ON h.dispatch=i.dispatch AND h.kind='response' WHERE a.event=? AND a.run_id=? AND a.invocation=? ORDER BY h.rowid DESC LIMIT 1`, event, c.Run, previous).Scan(&raw); err != nil {
			return err
		}
		var evidence DispatchEvidence
		if json.Unmarshal(raw, &evidence) != nil || evidence.OAuth == nil || evidence.OAuth.NoDispatch {
			return ErrConflict
		}
		_, invalid := parseTokenAssessment(event, evidence.OAuth.Result)
		if invalid == nil || errors.Is(invalid, ErrRunWaiting) {
			return ErrConflict
		}
		// drainSettlement must have accounted for the ended call and released it.
		_, budget, err := loadCallBudget(ctx, tx, c.Run)
		if err != nil {
			return err
		}
		if !nativeBudgetSettled(budget) {
			return ErrConflict
		}
		id = "supervisor-format-" + budgetplan.Digest([]string{event, previous})
		feedback := "Your previous response at " + previous + " was received and settled but failed the response contract: " + invalid.Error() + ". Re-evaluate the same frozen input and return a corrected response with the exact field types. Do not change the request ID, claim allocation authority, or repeat completed work. " + tokenAssessmentShape
		_, err = tx.ExecContext(ctx, `INSERT INTO studio_token_corrections(invocation,event,previous,feedback) VALUES(?,?,?,?) ON CONFLICT(previous) DO NOTHING`, id, event, previous, feedback)
		return err
	})
	return
}

func (e *AgentExecutor) tokenAttemptBudget(ctx context.Context, c LoopCommand, invocation string) error {
	// Existing intents go through tokenConductorResponse's no-redispatch fence,
	// including unknown responses. A resource cap cannot discard their settlement.
	var existing bool
	err := e.store.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM studio_http_intents i JOIN studio_selections s ON s.id=i.selection WHERE i.run_id=? AND s.invocation=?)`, c.Run, invocation).Scan(&existing)
	if err != nil || existing {
		return err
	}
	var result LoopResult
	stopped, err := e.store.nativeBudgetStop(ctx, c, &result)
	if stopped && err == nil {
		return errTokenAttemptBudget
	}
	return err
}
