package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
)

// DispatchCommand uses the stored selection, never a caller-supplied route or secret.
type DispatchCommand struct {
	Lane      LaneRef
	Run       AgentRunID
	Selection string
	Input     ChatInput
}

// DispatchEvidence is a canonical event stream for the complete-response adapter:
// intent -> response (including usage), or intent -> unknown. Absence of a response
// after restart is unknown, never permission to replay. Body bytes are not journaled.
type DispatchEvidence struct {
	Dispatch      string
	Reservation   ReservationResult
	RequestDigest [32]byte
	Output        ChatOutput
	Status        int
	Context       ContextObservation
	OAuth         *OAuthDispatchEvidence `json:",omitempty"`
}

func (s *Store) beginDispatch(ctx context.Context, c DispatchCommand, body []byte) (selection SelectionReceipt, out DispatchEvidence, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if e := checkRun(ctx, tx, c.Lane, c.Run); e != nil {
			return e
		}
		var raw, reserved []byte
		if e := tx.QueryRowContext(ctx, `SELECT s.receipt,r.receipt FROM studio_selections s JOIN studio_selection_reservations r ON r.selection=s.id WHERE s.id=? AND s.run_id=?`, c.Selection, c.Run).Scan(&raw, &reserved); e != nil {
			return e
		}
		if e := json.Unmarshal(raw, &selection); e != nil {
			return e
		}
		if e := json.Unmarshal(reserved, &out.Reservation); e != nil {
			return e
		}
		b := selection.Binding
		if out.Reservation.ReservationID == "" || out.Reservation.Binding != b || b.AgentRun != string(c.Run) || b.Route.Provider != "openai" || b.Route.Model != c.Input.Model {
			return ErrConflict
		}
		observation, e := MeasureContext(c.Input, body)
		if e != nil {
			return e
		}
		out.Context = observation
		out.Dispatch = b.Dispatch
		out.RequestDigest = sha256.Sum256(body)
		if e := rejectRepeatedContext(ctx, tx, c.Run, out.RequestDigest); e != nil {
			return e
		}
		out.Output.Outcome = EffectUnknown
		encoded, e := json.Marshal(out)
		if e != nil {
			return e
		}
		_, e = tx.ExecContext(ctx, `INSERT INTO studio_http_intents(dispatch,run_id,selection,evidence) VALUES(?,?,?,?)`, b.Dispatch, c.Run, c.Selection, encoded)
		return e
	})
	return
}

func (s *Store) saveDispatch(ctx context.Context, out DispatchEvidence) error {
	raw, err := json.Marshal(out)
	if err != nil {
		return err
	}
	return s.transaction(ctx, func(tx *sql.Tx) error {
		_, e := tx.ExecContext(ctx, `INSERT INTO studio_http_responses(dispatch,evidence) VALUES(?,?)`, out.Dispatch, raw)
		if e != nil {
			return e
		}
		if out.OAuth != nil {
			return saveOAuthMeter(ctx, tx, out)
		}
		return nil
	})
}

// DispatchEvidence enforces the same private Lane boundary as manifest queries.
func (s *Store) DispatchEvidence(ctx context.Context, lane LaneRef, run AgentRunID, dispatch string) (out DispatchEvidence, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if e := checkRun(ctx, tx, lane, run); e != nil {
			return e
		}
		var raw []byte
		if e := tx.QueryRowContext(ctx, `SELECT COALESCE(r.evidence,i.evidence) FROM studio_http_intents i LEFT JOIN studio_http_responses r ON r.dispatch=i.dispatch WHERE i.dispatch=? AND i.run_id=?`, dispatch, run).Scan(&raw); e != nil {
			return e
		}
		return json.Unmarshal(raw, &out)
	})
	return
}

// Credentials are resolved only inside the HTTP boundary after durable intent.
func (s *Store) dispatchCredential(ctx context.Context, selection SelectionReceipt) (secret []byte, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		route := selection.Binding.Route
		account, e := accountAt(ctx, tx, AccountID(route.Account))
		if e != nil {
			return e
		}
		if account.Revision != selection.AccountRevision || account.CredentialRevision != selection.CredentialRevision || account.Spec.QuotaGroup != route.Group || !accountEligible(account, admittedRoute{Provider: route.Provider, Model: route.Model}) {
			return ErrConflict
		}
		// OAuth envelopes must never reach the legacy API-key transport.
		if account.PrincipalRef != "" {
			return ErrUnavailable
		}
		var protected []byte
		if e = tx.QueryRowContext(ctx, `SELECT protected FROM studio_credentials WHERE revision=? AND account=?`, account.CredentialRevision, account.ID).Scan(&protected); e != nil {
			return ErrUnavailable
		}
		defer clear(protected)
		secret, e = unprotectCredential(protected)
		return e
	})
	if err != nil {
		clear(secret)
		return nil, err
	}
	return
}
