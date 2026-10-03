package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

type tokenFormatError struct{ cause error }

func (e *tokenFormatError) Error() string { return e.cause.Error() }

const tokenAssessmentShape = `The response is one JSON object, without markdown or extra fields. Types are exact: Request, State, Correction, Plan, Recovery, MarginBasis, Assumptions, Confidence are strings (use "" for an absent string, never null or an array). Evidence and Completed are arrays of strings (never objects). Remaining is an array of objects with Work and Basis strings, Calls/InputPerCall/OutputPerCall nonnegative integers, and Samples an array of strings. Margin is a nonnegative integer. Example shape only; use the actual request ID and grounded estimates: {"Request":"exact request ID","State":"advancing","Evidence":["source reference and observation"],"Completed":[],"Correction":"","Plan":"remaining work plan","Recovery":"","Remaining":[{"Work":"unfinished activity","Basis":"evidence-based estimate","Calls":1,"InputPerCall":1000,"OutputPerCall":300,"Samples":[]}],"Margin":100,"MarginBasis":"uncertainty rationale","Assumptions":"estimate assumptions","Confidence":"estimate confidence"}. Keep complete/recovery_required Remaining empty and Margin zero.`

// A correction or abandoned-call retry belongs to the same frozen assessment.
// Each is a new durable invocation, never a resend of an existing HTTP intent.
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
		var persistence *tokenPersistenceError
		if errors.As(err, &persistence) {
			return out, tokenWait(tokenAssessmentPersistenceWait, err)
		}
		var invalid *tokenFormatError
		if !errors.As(err, &invalid) {
			if err == nil {
				return out, nil
			}
			retried, retryErr := e.store.retriedModelCall(ctx, c.Run, id+"-http")
			if retryErr != nil {
				var retryPersistence *modelRetryPersistenceError
				if errors.As(retryErr, &retryPersistence) {
					return out, modelRetryWait(retryErr)
				}
				return out, retryErr
			}
			if !retried {
				return out, err
			}
		}
		id, err = e.store.prepareTokenCorrection(ctx, c, request.ID, id)
		if err != nil {
			var persistence *tokenPersistenceError
			if errors.As(err, &persistence) {
				return out, tokenWait(tokenAssessmentPersistenceWait, err)
			}
			return out, err
		}
	}
}

// The owner requires a settled invalid response or an authenticated retry
// disposition. An error string or an unknown response alone grants no authority.
func (s *Store) prepareTokenCorrection(ctx context.Context, c LoopCommand, event, previous string) (id string, err error) {
	err = s.loopTransaction(ctx, func(tx *sql.Tx) error {
		if err := checkLoopFence(ctx, tx, c.Run, c.Claim, c.cursor); err != nil {
			return err
		}
		var raw []byte
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(h.evidence,i.evidence) FROM studio_token_invocations a JOIN studio_selections s ON s.invocation=a.invocation AND json_extract(s.owner,'$.Studio.AgentRun')=a.run_id JOIN studio_http_intents i ON i.selection=s.id LEFT JOIN studio_http_responses h ON h.dispatch=i.dispatch AND h.kind='response' WHERE a.event=? AND a.run_id=? AND a.invocation=? ORDER BY i.rowid DESC LIMIT 1`, event, c.Run, previous).Scan(&raw); err != nil {
			return err
		}
		var evidence DispatchEvidence
		if json.Unmarshal(raw, &evidence) != nil || evidence.Invocation == nil || evidence.Invocation.NoDispatch {
			return ErrConflict
		}
		feedback, err := tokenCorrectionFeedback(ctx, tx, c.Run, event, previous, evidence)
		if err != nil {
			return err
		}
		// Drain the ended call or retry disposition before admitting a successor.
		_, budget, err := loadCallBudget(ctx, tx, c.Run)
		if err != nil {
			return err
		}
		if !runBudgetSettled(budget) {
			return ErrConflict
		}
		id = "supervisor-format-" + budgetplan.Digest([]string{event, previous})
		_, err = tx.ExecContext(ctx, `INSERT INTO studio_token_corrections(invocation,event,previous,feedback) VALUES(?,?,?,?) ON CONFLICT(previous) DO NOTHING`, id, event, previous, feedback)
		return err
	})
	err = tokenPersistenceBoundary(err)
	return
}

func tokenCorrectionFeedback(ctx context.Context, tx *sql.Tx, run AgentRunID, event, previous string, evidence DispatchEvidence) (string, error) {
	if evidence.Dispatch != previous+"-http" || evidence.Invocation.Request.ID != previous || evidence.Invocation.Request.OutputContract != "token_assessment" {
		return "", ErrConflict
	}
	retried, err := checkpointRetryRecord(ctx, tx, run, evidence.Dispatch)
	if err != nil {
		return "", err
	}
	if retried {
		if err := requireTokenCredentialRepair(ctx, tx, evidence); err != nil {
			return "", err
		}
		return "The previous attempt at " + previous + " did not yield a usable assessment. Its remote effect and usage remain recorded separately. Evaluate the same frozen input in this new attempt; do not infer a previous decision or change the request ID. " + tokenAssessmentShape, nil
	}
	_, invalid := parseTokenAssessment(event, evidence.Invocation.Result)
	if invalid == nil || errors.Is(invalid, ErrRunWaiting) {
		return "", ErrConflict
	}
	return "Your previous response at " + previous + " was received and settled but failed the response contract: " + invalid.Error() + ". Re-evaluate the same frozen input and return a corrected response with the exact field types. Do not change the request ID, claim allocation authority, or repeat completed work. " + tokenAssessmentShape, nil
}

func requireTokenCredentialRepair(ctx context.Context, tx *sql.Tx, evidence DispatchEvidence) error {
	if evidence.Status != http.StatusUnauthorized || evidence.Invocation == nil {
		return nil
	}
	grant := evidence.OAuth.Grant
	account, err := accountAt(ctx, tx, grant.Account)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if account.Spec.Active && account.Spec.Auth == AuthReady && account.CredentialRevision == grant.CredentialRevision {
		return selectionFailure(ErrAccountUnavailable, "account_authentication_required")
	}
	return nil
}

func (e *AgentExecutor) admitTokenAttempt(ctx context.Context, c LoopCommand, invocation string) error {
	// Existing intents go through tokenConductorResponse's no-redispatch fence,
	// including unknown responses. Their settlement remains mandatory.
	var existing bool
	err := e.store.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM studio_http_intents i JOIN studio_selections s ON s.id=i.selection WHERE json_extract(i.owner,'$.Studio.AgentRun')=? AND s.invocation=?)`, c.Run, invocation).Scan(&existing)
	if err != nil || existing {
		return err
	}
	return e.store.invocationExecutionReady(ctx, c)
}
