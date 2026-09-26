package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

func (s *Store) beginOAuthDispatch(ctx context.Context, c CodexDispatchCommand, wire CodexEncodedInvocation) (selection SelectionReceipt, out DispatchEvidence, err error) {
	if err = s.authorizeInvocationRequest(ctx, c.Lane, c.Run, c.Request); err != nil {
		return
	}
	if err = s.authorizeCodexRoute(ctx, c.Lane, c.Run, c.Request); err != nil {
		return
	}
	binding, err := s.BindPreparedGrant(ctx, c.Prepared)
	if err != nil {
		return selection, out, err
	}
	var selectedRaw []byte
	if err = s.db.QueryRowContext(ctx, `SELECT receipt FROM studio_selections WHERE id=? AND run_id=?`, c.Selection, c.Run).Scan(&selectedRaw); err != nil {
		return selection, out, err
	}
	var selected SelectionReceipt
	if err = json.Unmarshal(selectedRaw, &selected); err != nil {
		return selection, out, err
	}
	prepared, err := prepareRunLogUpdate(c.Run, selected.Binding.Dispatch, publicRunLogUpdate("dispatch/"+selected.Binding.Dispatch+"/intent", selected.Binding.Invocation, "dispatch", selected.Binding.Dispatch, "dispatch_update", "", "pending"))
	if err != nil {
		return selection, out, err
	}
	var parked string
	var publication runLogCommit
	err = s.loopTransactionAfterCommit(ctx, func(tx *sql.Tx) error {
		if e := checkContextLoopFence(ctx, tx, c.Run); e != nil {
			return e
		}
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
			if errors.Is(e, ErrContextCapacity) {
				parked, e = recordCodexContextPark(ctx, tx, c, wire, out, binding)
				return e
			}
			return e
		}
		out.Dispatch, out.RequestDigest = b.Dispatch, wire.WireDigest
		out.Binding, e = dispatchContextBindingTx(ctx, tx, c)
		if e != nil {
			return e
		}
		out.OAuth = &OAuthDispatchEvidence{Grant: binding, CommonDigest: wire.CommonDigest, WireDigest: wire.WireDigest, Request: r}
		raw, e = json.Marshal(out)
		if e != nil {
			return e
		}
		_, e = tx.ExecContext(ctx, `INSERT INTO studio_http_intents(dispatch,run_id,selection,evidence) VALUES(?,?,?,?)`, b.Dispatch, c.Run, c.Selection, raw)
		if e != nil {
			return e
		}
		if e = recordIncludedRetrievalTx(ctx, tx, c.Run, c.Request); e != nil {
			return e
		}
		if e = recordDispatchProjection(ctx, tx, b, "intent", EvidenceInvocation, raw); e != nil {
			return e
		}
		return publication.appendPreparedTx(ctx, tx, prepared)
	}, func() { publication.publishLocked(s) })
	if err == nil && parked != "" {
		err = &codexContextPark{view: parked}
	}
	return
}

func dispatchContextBindingTx(ctx context.Context, tx *sql.Tx, c CodexDispatchCommand) (InvocationContextBinding, error) {
	if c.Request.OutputContract == "token_assessment" {
		return InvocationContextBinding{}, nil
	}
	view, err := loadContextView(ctx, tx, c.Run, c.ContextView)
	if err != nil {
		return InvocationContextBinding{}, err
	}
	return contextBinding(view), nil
}

// Admission is checked inside the same transaction as durable intent creation.
// Every invocation uses the same route, protected-context and capacity checks.
func admitOAuthDispatchRequest(ctx context.Context, tx *sql.Tx, c CodexDispatchCommand, selected SelectionReceipt, wire CodexEncodedInvocation) (ContextObservation, error) {
	o := ContextObservation{Policy: "codex-encoded-bytes-unverified", EnvelopeBytes: len(wire.Body)}
	var pending int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM studio_http_intents i LEFT JOIN studio_http_responses r ON r.dispatch=i.dispatch AND r.kind='response' WHERE i.run_id=? AND `+unresolvedCallIntentPredicate, c.Run).Scan(&pending); err != nil {
		return o, err
	}
	if pending != 0 {
		return o, ErrConflict
	}
	if err := oauthDispatchBudget(ctx, tx, c.Run, c.Request); err != nil {
		return o, err
	}
	model, err := oauthDispatchCatalog(ctx, tx, c.Request, selected)
	if err != nil {
		return o, err
	}
	if err := rejectRepeatedContext(ctx, tx, c.Run, wire.WireDigest); err != nil {
		return o, err
	}
	if err := validateSelectedCodexRequest(selected, c.Request); err != nil {
		return o, err
	}
	if err := validateCodexContextRequest(ctx, tx, c); err != nil {
		return o, err
	}
	if err := reauthorizeInvocationRetrieval(ctx, tx, c.Lane.Room.Project, c.Request); err != nil {
		return o, err
	}
	measured, err := measureCodexCapacity(c.Request, wire, model)
	if c.Request.OutputContract == "token_assessment" {
		return measured, err
	}
	view, loadErr := loadContextView(ctx, tx, c.Run, c.ContextView)
	if loadErr != nil {
		return o, loadErr
	}
	return mergeProjectionObservation(measured, view.Observation), err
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
	err = s.loopTransaction(ctx, func(tx *sql.Tx) error {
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

func oauthDispatchCatalog(ctx context.Context, tx *sql.Tx, r InvocationRequest, selected SelectionReceipt) (CatalogModel, error) {
	o, err := loadCodexCatalog(ctx, tx, r.RouteRevision)
	if err != nil {
		return CatalogModel{}, err
	}
	if err = validateObservationBinding(ctx, tx, o.Binding); err != nil {
		return CatalogModel{}, err
	}
	if _, err = matchCodexCatalog(o, r); err != nil {
		return CatalogModel{}, err
	}
	account, err := accountAt(ctx, tx, AccountID(selected.Binding.Route.Account))
	if err != nil {
		return CatalogModel{}, err
	}
	choice, err := storedRoleAccount(ctx, tx, account)
	if err != nil {
		return CatalogModel{}, err
	}
	if choice.Issue != "" {
		return CatalogModel{}, selectionFailure(ErrAccountUnavailable, choice.Issue)
	}
	latest, err := loadCodexCatalog(ctx, tx, choice.CatalogRevision)
	if err != nil {
		return CatalogModel{}, err
	}
	model, err := matchCodexCatalog(latest, r)
	if err != nil {
		return CatalogModel{}, selectionFailure(ErrAccountUnavailable, "model_capability_options_unavailable")
	}
	return model, nil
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
