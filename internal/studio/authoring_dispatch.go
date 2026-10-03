package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// GenerateAuthoring makes at most one provider call for the immutable request.
// Replays return stored evidence, including unknown, without entering transport.
// authorize is the trusted Bridge/Crew authority check, not request material.
func (e *CodexExecutor) GenerateAuthoring(ctx context.Context, c AuthoringCallRequest, authorize func(context.Context, *sql.Tx) error) (AuthoringCallResult, error) {
	revision, err := e.store.recordAuthoringCall(ctx, c)
	if err != nil {
		return AuthoringCallResult{}, err
	}
	owner, route, input, err := authoringCallInput(c, revision)
	if err != nil {
		return AuthoringCallResult{}, err
	}
	selected, err := e.store.selectAuthoringCall(ctx, c, owner, route, authorize)
	if err != nil {
		return AuthoringCallResult{}, err
	}
	prior, err := e.store.QueryAuthoringCall(ctx, c.Project, c.Principal, c.Request)
	if err != nil {
		return AuthoringCallResult{}, err
	}
	if prior.State != "selected" {
		return prior, nil
	}
	out, first, prepared, err := e.prepareAuthoringDispatch(ctx, c, owner, selected, input, authorize)
	if err != nil {
		persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		_ = e.store.closeUnsentAuthoring(persist, selected)
		recovered, _ := e.store.QueryAuthoringCall(persist, c.Project, c.Principal, c.Request)
		return recovered, err
	}
	if first {
		wire, encodeErr := EncodeCodexInvocation(out.Invocation.Request, nil, nil)
		if encodeErr != nil {
			return AuthoringCallResult{CallID: selected.ID, State: "response_unknown"}, encodeErr
		}
		out, err = e.transmitCall(ctx, out.Invocation.Request, wire, out, prepared.ConfigurationRevision, nil, func() ([]byte, string, error) {
			if err := e.store.transaction(ctx, func(tx *sql.Tx) error { return authorize(ctx, tx) }); err != nil {
				return nil, "", err
			}
			return e.store.oauthDispatchCredential(ctx, selected, out.OAuth.Grant)
		}, time.Now())
	}
	return parseAuthoringCallResult(selected.ID, out, revision.Draft.GoalRevision), err
}

func (e *CodexExecutor) prepareAuthoringDispatch(ctx context.Context, c AuthoringCallRequest, owner CallOwner, selected SelectionReceipt, input string, authorize func(context.Context, *sql.Tx) error) (DispatchEvidence, bool, AccountSnapshot, error) {
	var empty DispatchEvidence
	var prepared AccountSnapshot
	request, err := authoringInvocation(c, selected, input)
	if err != nil {
		return empty, false, prepared, err
	}
	wire, err := EncodeCodexInvocation(request, nil, nil)
	if err != nil {
		return empty, false, prepared, err
	}
	prepared, err = e.store.Account(ctx, AccountID(selected.Binding.Route.Account))
	if err != nil {
		return empty, false, prepared, err
	}
	grant, err := e.store.BindPreparedGrant(ctx, prepared)
	if err != nil {
		return empty, false, prepared, err
	}
	out, first, err := e.store.beginAuthoringDispatch(ctx, c, owner, selected, request, wire, grant, authorize)
	return out, first, prepared, err
}

func (s *Store) beginAuthoringDispatch(ctx context.Context, c AuthoringCallRequest, owner CallOwner, selected SelectionReceipt, request InvocationRequest, wire EncodedInvocation, grant GrantBinding, authorize func(context.Context, *sql.Tx) error) (out DispatchEvidence, first bool, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var raw []byte
		e := tx.QueryRowContext(ctx, `SELECT COALESCE(r.evidence,i.evidence) FROM studio_http_intents i LEFT JOIN studio_http_responses r ON r.dispatch=i.dispatch AND r.kind='response' WHERE i.selection=?`, selected.ID).Scan(&raw)
		if e == nil {
			return json.Unmarshal(raw, &out)
		}
		if !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		if e = admitAuthoringCallTx(ctx, tx, c, authorize); e != nil {
			return e
		}
		if e = validateAuthoringSelection(selected, owner, request, grant); e != nil {
			return e
		}
		if e = oauthSelectionAuthority(ctx, tx, selected, grant); e != nil {
			return e
		}
		model, e := oauthDispatchCatalog(ctx, tx, request, selected)
		if e != nil {
			return e
		}
		measured, e := measureCodexCapacity(request, wire, model)
		if e != nil {
			return e
		}
		out = DispatchEvidence{Dispatch: selected.Binding.Dispatch, Operation: CallOperation{OperationID: selected.ID, Binding: selected.Binding}, RequestDigest: wire.WireDigest, Context: measured,
			Invocation: &InvocationDispatchEvidence{CommonDigest: wire.CommonDigest, Request: request}, OAuth: &OAuthDispatchEvidence{Grant: grant, WireDigest: wire.WireDigest}}
		if e = saveCallIntentTx(ctx, tx, owner, out); e != nil {
			return e
		}
		first = true
		return nil
	})
	return
}

func validateAuthoringSelection(selected SelectionReceipt, owner CallOwner, request InvocationRequest, grant GrantBinding) error {
	b := selected.Binding
	if b.Authoring != owner.Authoring || b.Project != owner.Project || b.AgentRun != "" || b.RunID != "" || b.Invocation != request.ID {
		return ErrConflict
	}
	if b.Route.Provider != request.Scope.Provider || b.Route.Model != request.Scope.Model || b.Route.Account != string(grant.Account) || request.Scope.Principal != grant.PrincipalRef {
		return ErrConflict
	}
	return validateSelectedCodexRequest(selected, request)
}

// QueryAuthoringCall is read-only and needs no current mutation authority. It
// returns only this principal's proposal/usage, never credentials/private replay.
func (s *Store) QueryAuthoringCall(ctx context.Context, project, principal, request string) (out AuthoringCallResult, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var call, kind string
		var raw []byte
		var revision uint64
		e := tx.QueryRowContext(ctx, `SELECT l.call_id,COALESCE(r.kind,''),COALESCE(r.evidence,i.evidence,X''),c.revision FROM studio_authoring_calls c JOIN studio_authoring_call_links l USING(project,principal,request_id)
   LEFT JOIN studio_http_intents i ON i.selection=l.call_id LEFT JOIN studio_http_responses r ON r.call_id=l.call_id AND r.kind IN ('response','pre_intent_no_send') WHERE c.project=? AND c.principal=? AND c.request_id=?`, project, principal, request).Scan(&call, &kind, &raw, &revision)
		if e != nil {
			return e
		}
		out = AuthoringCallResult{CallID: call, State: "selected"}
		if kind == "pre_intent_no_send" {
			out.State = "not_dispatched"
			return nil
		}
		if len(raw) == 0 {
			return nil
		}
		var evidence DispatchEvidence
		if e = json.Unmarshal(raw, &evidence); e != nil {
			return e
		}
		// Parsing assigns the original Goal revision, not the current editable head.
		var requestRaw []byte
		if e = tx.QueryRowContext(ctx, `SELECT request FROM studio_authoring_calls WHERE project=? AND principal=? AND request_id=?`, project, principal, request).Scan(&requestRaw); e != nil {
			return e
		}
		var c AuthoringCallRequest
		if e = json.Unmarshal(requestRaw, &c); e != nil {
			return e
		}
		original, e := queryAuthoringDraft(ctx, tx, project, c.Case, revision)
		if e != nil {
			return e
		}
		out = parseAuthoringCallResult(call, evidence, original.Draft.GoalRevision)
		return nil
	})
	return
}
