package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

func (s *Store) beginOAuthDispatch(ctx context.Context, c CodexDispatchCommand, wire CodexEncodedInvocation) (selection SelectionReceipt, out DispatchEvidence, err error) {
	if c.Request.Scope.Protocol == CodexProductionRevision {
		if err = s.authorizeNativeRequest(ctx, c.Lane, c.Run, c.Request); err != nil {
			return
		}
		if err = s.authorizeCodexRoute(ctx, c.Lane, c.Run, c.Request); err != nil {
			return
		}
	}
	binding, err := s.BindPreparedGrant(ctx, c.Prepared)
	if err != nil {
		return selection, out, err
	}
	var parked string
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
		b, r := selection.Binding, c.Request
		if e := oauthRequestBinding(c, out.Reservation, b, binding); e != nil {
			return e
		}
		if e := oauthSelectionAuthority(ctx, tx, selection, binding); e != nil {
			return e
		}
		var e error
		out.Context, e = admitOAuthDispatchRequest(ctx, tx, c, selection, wire)
		if e != nil {
			if errors.Is(e, ErrContextCapacity) && r.Scope.Protocol == CodexProductionRevision {
				parked, e = recordCodexContextPark(ctx, tx, c, wire, out, binding)
				return e
			}
			return e
		}
		out.Dispatch, out.RequestDigest = b.Dispatch, wire.WireDigest
		out.Output.Outcome = EffectUnknown
		out.OAuth = &OAuthDispatchEvidence{Grant: binding, CommonDigest: wire.CommonDigest, WireDigest: wire.WireDigest, Request: r}
		raw, e = json.Marshal(out)
		if e != nil {
			return e
		}
		_, e = tx.ExecContext(ctx, `INSERT INTO studio_http_intents(dispatch,run_id,selection,evidence) VALUES(?,?,?,?)`, b.Dispatch, c.Run, c.Selection, raw)
		return e
	})
	if err == nil && parked != "" {
		err = &codexContextPark{view: parked}
	}
	return
}

// Admission is checked inside the same transaction as durable intent creation.
// The V1 seam remains available only to private transport fixtures/reconciliation.
func admitOAuthDispatchRequest(ctx context.Context, tx *sql.Tx, c CodexDispatchCommand, selected SelectionReceipt, wire CodexEncodedInvocation) (ContextObservation, error) {
	o := ContextObservation{Policy: "codex-encoded-bytes-unverified-v1", EnvelopeBytes: len(wire.Body)}
	var pending int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM studio_http_intents i LEFT JOIN studio_http_responses r ON r.dispatch=i.dispatch WHERE i.run_id=? AND r.dispatch IS NULL`, c.Run).Scan(&pending); err != nil {
		return o, err
	}
	if pending != 0 {
		return o, ErrConflict
	}
	if err := oauthDispatchBudget(ctx, tx, c.Run, c.Request); err != nil {
		return o, err
	}
	if err := oauthDispatchCatalog(ctx, tx, c.Request); err != nil {
		return o, err
	}
	if err := rejectRepeatedContext(ctx, tx, c.Run, wire.WireDigest); err != nil {
		return o, err
	}
	if c.Request.Scope.Protocol == CodexProductionRevision {
		if err := validateSelectedCodexRequest(selected, c.Request); err != nil {
			return o, err
		}
		if err := validateCodexContextRequest(ctx, tx, c); err != nil {
			return o, err
		}
		return admitCodexCapacity(ctx, tx, c.Request, wire)
	}
	return o, nil
}

// Selection's observed revision remains unchanged. Only a proven refresh winner
// in the same authority generation may supply a different actual credential.
func oauthSelectionAuthority(ctx context.Context, tx *sql.Tx, selection SelectionReceipt, binding GrantBinding) error {
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT snapshot FROM studio_accounts WHERE id=? AND revision=?`, binding.Account, selection.AccountRevision).Scan(&raw); err != nil {
		return err
	}
	var old AccountSnapshot
	if err := json.Unmarshal(raw, &old); err != nil {
		return err
	}
	current, err := accountAt(ctx, tx, binding.Account)
	if err != nil {
		return err
	}
	if err = validateOAuthAccountSelection(old, current, selection, binding); err != nil {
		return err
	}
	var uncertain int
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM studio_refresh_claims WHERE credential=? AND state='refresh_unknown'`, binding.CredentialRevision).Scan(&uncertain); err != nil {
		return err
	}
	if uncertain != 0 {
		return ErrRefreshUnknown
	}
	if old.CredentialRevision != binding.CredentialRevision {
		var winner string
		if err = tx.QueryRowContext(ctx, `SELECT winner FROM studio_refresh_claims WHERE credential=? AND account=? AND generation=? AND principal=? AND state='committed'`, old.CredentialRevision, old.ID, old.AuthGeneration, old.PrincipalRef).Scan(&winner); err != nil {
			return err
		}
		if winner != binding.CredentialRevision {
			return ErrConflict
		}
	}
	return nil
}

func (s *Store) oauthDispatchCredential(ctx context.Context, selection SelectionReceipt, binding GrantBinding) (access []byte, workspace string, err error) {
	prepared, err := s.Account(ctx, binding.Account)
	if err != nil {
		return nil, "", err
	}
	actual, err := s.BindPreparedGrant(ctx, prepared)
	if err != nil {
		return nil, "", err
	}
	if actual != binding {
		return nil, "", ErrConflict
	}
	var protected []byte
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if e := oauthSelectionAuthority(ctx, tx, selection, binding); e != nil {
			return e
		}
		if e := tx.QueryRowContext(ctx, `SELECT workspace FROM studio_principals WHERE ref=?`, binding.PrincipalRef).Scan(&workspace); e != nil {
			return e
		}
		return tx.QueryRowContext(ctx, `SELECT protected FROM studio_credentials WHERE account=? AND revision=?`, binding.Account, binding.CredentialRevision).Scan(&protected)
	})
	if err != nil {
		return nil, "", err
	}
	defer clear(protected)
	plain, err := unprotectCredential(protected)
	if err != nil {
		return nil, "", ErrUnavailable
	}
	defer clear(plain)
	var payload struct {
		Access string `json:"access_token"`
	}
	if json.Unmarshal(plain, &payload) != nil || payload.Access == "" {
		return nil, "", ErrUnavailable
	}
	return []byte(payload.Access), workspace, nil
}

func oauthRequestBinding(c CodexDispatchCommand, reservation ReservationResult, b CallBinding, binding GrantBinding) error {
	r := c.Request
	if reservation.ReservationID == "" || reservation.Binding != b || b.AgentRun != string(c.Run) || b.Invocation != r.ID || b.Route.Provider != r.Scope.Provider || b.Route.Model != r.Scope.Model || b.Route.Account != string(binding.Account) || r.Scope.Principal != binding.PrincipalRef || r.CapabilityRevision != r.Scope.Protocol {
		return ErrConflict
	}
	return nil
}

func oauthDispatchBudget(ctx context.Context, tx *sql.Tx, run AgentRunID, r InvocationRequest) error {
	var raw []byte
	var admission AdmissionSnapshot
	if e := tx.QueryRowContext(ctx, `SELECT admission FROM studio_runs WHERE run_id=?`, run).Scan(&raw); e != nil {
		return e
	}
	if e := json.Unmarshal(raw, &admission); e != nil {
		return e
	}
	summary := BudgetSummary{Limits: admission.Budget}
	var head AgentRunID
	e := tx.QueryRowContext(ctx, `SELECT head,summary FROM studio_budget_accounts WHERE identity=?`, budgetIdentity(admission)).Scan(&head, &raw)
	if e == nil {
		if head != run {
			return ErrConflict
		}
		if e = json.Unmarshal(raw, &summary); e != nil {
			return e
		}
	} else if e != sql.ErrNoRows {
		return e
	} else {
		claimed, err := claimBudget(ctx, tx, run)
		if err != nil {
			return err
		}
		summary = *claimed
	}
	if summary.InvocationBudgetStop(r) != "" {
		return ErrUnavailable
	}
	return nil
}

func oauthDispatchCatalog(ctx context.Context, tx *sql.Tx, r InvocationRequest) error {
	if r.Scope.Protocol == CodexProductionRevision {
		o, err := loadCodexCatalog(ctx, tx, r.RouteRevision)
		if err != nil {
			return err
		}
		_, err = matchCodexCatalog(o, r)
		return err
	}
	var raw []byte
	// Catalog identity is read from its immutable observation, never a caller route.
	var catalog CatalogObservation
	if e := tx.QueryRowContext(ctx, `SELECT evidence FROM studio_observations WHERE kind='catalog' AND revision=?`, r.RouteRevision).Scan(&raw); e != nil {
		return e
	}
	if e := json.Unmarshal(raw, &catalog); e != nil {
		return e
	}
	if e := validateCatalog(catalog); e != nil {
		return e
	}
	if catalog.Scope.Principal != r.Scope.Principal || !freshObservation(catalog.ObservedAt, time.Now()) {
		return ErrUnavailable
	}
	found := false
	for _, model := range catalog.Models {
		if model.ID == r.Scope.Model {
			found = true
		}
	}
	if !found {
		return ErrUnavailable
	}
	return nil
}

func validateOAuthAccountSelection(old, current AccountSnapshot, selection SelectionReceipt, binding GrantBinding) error {
	if old.CredentialRevision != selection.CredentialRevision || old.PrincipalRef != binding.PrincipalRef || old.AuthGeneration != binding.AuthGeneration || !old.Spec.Active || old.Spec.Auth != AuthReady || !sameGrant(current, refreshClaim{Account: binding.Account, Generation: binding.AuthGeneration, Principal: binding.PrincipalRef, Credential: binding.CredentialRevision}) || !current.Spec.Active || current.Spec.QuotaGroup != selection.Binding.Route.Group {
		return ErrConflict
	}
	route := admittedRoute{Provider: selection.Binding.Route.Provider, Model: selection.Binding.Route.Model}
	if selection.Catalog != nil {
		route.Protocol = selection.Catalog.Profile
	}
	if current.ConfigurationRevision != old.ConfigurationRevision || !accountEligible(current, route) {
		return ErrConflict
	}
	return nil
}
