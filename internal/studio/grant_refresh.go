package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

var ErrRefreshUnknown = errors.New("refresh_unknown: reconnect required")

type refreshClaim struct {
	Account                        AccountID
	Generation                     uint64
	Principal, Credential, Command string
}

func sameGrant(a AccountSnapshot, c refreshClaim) bool {
	return a.ID == c.Account && a.AuthGeneration == c.Generation && a.PrincipalRef == c.Principal && a.CredentialRevision == c.Credential && a.Spec.Auth == AuthReady
}

// claimRefresh durably fences the old token before any I/O. Even a pre-send crash
// is conservatively unknown; elapsed time never authorizes another exchange.
func (s *Store) claimRefresh(ctx context.Context, a AccountSnapshot) (c refreshClaim, err error) {
	command, err := newID("refresh-")
	if err != nil {
		return c, ErrUnavailable
	}
	c = refreshClaim{a.ID, a.AuthGeneration, a.PrincipalRef, a.CredentialRevision, command}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		current, e := accountAt(ctx, tx, a.ID)
		if e != nil {
			return e
		}
		if !sameGrant(current, c) || c.Principal == "" {
			return ErrConflict
		}
		var state string
		e = tx.QueryRowContext(ctx, `SELECT state FROM studio_refresh_claims WHERE credential=?`, c.Credential).Scan(&state)
		if e == nil {
			return ErrRefreshUnknown
		}
		if !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		_, e = tx.ExecContext(ctx, `INSERT INTO studio_refresh_claims VALUES(?,?,?,?,?,'refresh_unknown','')`, c.Credential, c.Account, c.Generation, c.Principal, c.Command)
		return e
	})
	return
}

func (s *Store) commitRefresh(ctx context.Context, c refreshClaim, g verifiedGrant) (out AccountSnapshot, err error) {
	if g.payload == nil {
		return out, ErrUnavailable
	}
	defer func() { clear(g.payload.value); g.payload.value = nil }()
	if g.provider != "openai" || g.issuer != CodexProfile().Issuer || len(g.payload.value) == 0 || len(g.payload.value) > 16384 {
		return out, ErrUnavailable
	}
	protected, err := protectCredential(g.payload.value)
	if err != nil {
		return out, ErrUnavailable
	}
	defer clear(protected)
	revision, err := newID("credential-")
	if err != nil {
		return out, ErrUnavailable
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		a, e := accountAt(ctx, tx, c.Account)
		if e != nil {
			return e
		}
		if !sameGrant(a, c) {
			return ErrConflict
		}
		principal, e := bindGrantPrincipal(ctx, tx, a, g)
		if e != nil || principal != c.Principal {
			return ErrConflict
		}
		result, e := tx.ExecContext(ctx, `UPDATE studio_refresh_claims SET state='committed',winner=? WHERE credential=? AND account=? AND generation=? AND principal=? AND command=? AND state='refresh_unknown'`, revision, c.Credential, c.Account, c.Generation, c.Principal, c.Command)
		if e != nil {
			return e
		}
		n, e := result.RowsAffected()
		if e != nil || n != 1 {
			return ErrConflict
		}
		out = a
		out.Revision++
		out.CredentialRevision = revision
		if _, e = tx.ExecContext(ctx, `INSERT INTO studio_credential_metadata VALUES(?,?,?,?,?)`, revision, a.ID, "oauth", principal, a.AuthGeneration); e != nil {
			return e
		}
		if _, e = tx.ExecContext(ctx, `INSERT INTO studio_credentials VALUES(?,?,?)`, revision, a.ID, protected); e != nil {
			return e
		}
		request, _ := json.Marshal(c)
		if e = s.saveAccount(ctx, tx, c.Command, request, out); e != nil {
			return e
		}
		_, e = tx.ExecContext(ctx, `DELETE FROM studio_credentials WHERE account=? AND revision<>?`, a.ID, revision)
		return e
	})
	if err != nil {
		return AccountSnapshot{}, err
	}
	return
}

// GrantBinding records actual authorization separately from selection observation.
// Production dispatch wiring is intentionally not enabled by this boundary.
type GrantBinding struct {
	Account                          AccountID
	AuthGeneration                   uint64
	PrincipalRef, CredentialRevision string
}

func (s *Store) BindPreparedGrant(ctx context.Context, prepared AccountSnapshot) (out GrantBinding, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		a, e := accountAt(ctx, tx, prepared.ID)
		if e != nil {
			return e
		}
		if !a.Spec.Active || !prepared.Spec.Active || prepared.Spec.Auth != AuthReady || !sameGrant(a, refreshClaim{Account: prepared.ID, Generation: prepared.AuthGeneration, Principal: prepared.PrincipalRef, Credential: prepared.CredentialRevision}) {
			return ErrConflict
		}
		// Historical ready snapshots are readable, but only persisted verified
		// identity and immutable OAuth metadata can authorize a new binding.
		var verified bool
		e = tx.QueryRowContext(ctx, `SELECT EXISTS(
 SELECT 1 FROM studio_credential_metadata m JOIN studio_principals p ON p.ref=m.principal
 WHERE m.revision=? AND m.account=? AND m.kind='oauth' AND m.principal=?
 AND m.principal<>'' AND m.generation=? AND m.generation>0
 AND p.account=m.account AND p.provider=? AND p.provider='openai'
 AND p.issuer=? AND p.subject<>'' AND p.workspace<>'')`,
			a.CredentialRevision, a.ID, a.PrincipalRef, a.AuthGeneration, a.Spec.Provider, CodexProfile().Issuer).Scan(&verified)
		if e != nil {
			return e
		}
		if !verified {
			return ErrConflict
		}
		var count int
		if e = tx.QueryRowContext(ctx, `SELECT count(*) FROM studio_refresh_claims WHERE credential=? AND state='refresh_unknown'`, a.CredentialRevision).Scan(&count); e != nil {
			return e
		}
		if count != 0 {
			return ErrRefreshUnknown
		}
		out = GrantBinding{a.ID, a.AuthGeneration, a.PrincipalRef, a.CredentialRevision}
		return nil
	})
	return
}
