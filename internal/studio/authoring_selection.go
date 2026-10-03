package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

func authoringSelectionTx(ctx context.Context, tx *sql.Tx, c AuthoringCallRequest) (out SelectionReceipt, err error) {
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT s.receipt FROM studio_authoring_call_links l JOIN studio_selections s ON s.id=l.call_id WHERE l.project=? AND l.principal=? AND l.request_id=?`, c.Project, c.Principal, c.Request).Scan(&raw)
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	return
}

func (s *Store) selectAuthoringCall(ctx context.Context, c AuthoringCallRequest, owner CallOwner, route admittedRoute, authorize func(context.Context, *sql.Tx) error) (out SelectionReceipt, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error { var e error; out, e = authoringSelectionTx(ctx, tx, c); return e })
	if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	candidates, err := s.authoringCandidates(ctx, route)
	if err != nil {
		return out, err
	}
	request, err := json.Marshal(c)
	if err != nil {
		return out, err
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var e error
		out, e = authoringSelectionTx(ctx, tx, c)
		if !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		if e = admitAuthoringCallTx(ctx, tx, c, authorize); e != nil {
			return e
		}
		invocation, e := newID("authoring-invocation-")
		if e != nil {
			return e
		}
		dispatch, e := newID("authoring-dispatch-")
		if e != nil {
			return e
		}
		binding := CallBinding{Project: c.Project, Authoring: owner.Authoring, Invocation: invocation, Dispatch: dispatch}
		out, e = reserveCallAccountTx(ctx, tx, route.Provider, candidates, "", binding)
		if e != nil {
			return e
		}
		if e = saveCallSelectionTx(ctx, tx, owner, invocation, dispatch, 0, request, out); e != nil {
			return e
		}
		_, e = tx.ExecContext(ctx, `INSERT INTO studio_authoring_call_links VALUES(?,?,?,?)`, c.Project, c.Principal, c.Request, out.ID)
		return e
	})
	return
}

func (s *Store) authoringCandidates(ctx context.Context, route admittedRoute) ([]selectionCandidate, error) {
	var ids []AccountID
	err := s.transaction(ctx, func(tx *sql.Tx) error { var e error; ids, e = globalAccountIDs(ctx, tx); return e })
	if err != nil {
		return nil, err
	}
	var candidates []selectionCandidate
	for _, id := range ids {
		account, e := s.prepareCallAccount(ctx, id, route)
		if errors.Is(e, ErrAccountUnavailable) {
			continue
		}
		if e != nil {
			return nil, e
		}
		reason, e := s.sharedQuotaStatus(ctx, account.Spec.QuotaGroup, time.Now(), false)
		if e != nil {
			return nil, e
		}
		if reason != "" {
			continue
		}
		candidate, e := s.catalogCallCandidate(ctx, account, route)
		if errors.Is(e, ErrAccountUnavailable) {
			continue
		}
		if e != nil {
			return nil, e
		}
		candidates = append(candidates, candidate)
	}
	if len(candidates) == 0 {
		return nil, ErrAccountUnavailable
	}
	return candidates, nil
}

// This gate is repeated in the intent transaction. Stored request identity is
// immutable; current authoring head is a generation gate, never a publish gate.
func admitAuthoringCallTx(ctx context.Context, tx *sql.Tx, c AuthoringCallRequest, authorize func(context.Context, *sql.Tx) error) error {
	if authorize == nil {
		return ErrConflict
	}
	if err := authorize(ctx, tx); err != nil {
		return err
	}
	head, err := queryAuthoringDraft(ctx, tx, c.Project, c.Case, 0)
	if err != nil {
		return err
	}
	if head.Revision != c.Revision || head.Digest != c.Digest || head.Principal != c.Principal {
		return ErrConflict
	}
	var unresolved int
	err = tx.QueryRowContext(ctx, `SELECT count(*) FROM studio_http_intents i LEFT JOIN studio_http_responses r ON r.dispatch=i.dispatch AND r.kind='response'
 WHERE json_extract(i.owner,'$.Kind')='authoring' AND json_extract(i.owner,'$.Project')=? AND json_extract(i.owner,'$.Authoring.Principal')=?
 AND (r.dispatch IS NULL OR (COALESCE(json_extract(r.evidence,'$.OAuth.NoDispatch'),0)=0 AND COALESCE(json_extract(r.evidence,'$.OAuth.Result.terminal.effect'),'')<>'ended'))`, c.Project, c.Principal).Scan(&unresolved)
	if err != nil {
		return err
	}
	if unresolved != 0 {
		return ErrConflict
	}
	return nil
}
