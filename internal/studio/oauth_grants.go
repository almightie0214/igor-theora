package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// verifiedGrant is an internal adapter result, never an operator DTO. Only the
// provider verifier may construct it after validating the entire token response.
// Codex acquisition constructs it after signature and claim validation; refresh
// may retain only the identity of its existing protected, verified grant.
// Payload is a provider-private envelope; persistence does not parse OAuth wire.
type verifiedGrant struct {
	provider, issuer, subject, workspace string
	name                                 string
	payload                              *CredentialInput
}

func (verifiedGrant) String() string   { return "[redacted]" }
func (verifiedGrant) GoString() string { return "[redacted]" }

type grantActivation struct {
	Command            string
	Account            AccountID
	ExpectedRevision   uint64
	AuthGeneration     uint64
	CredentialRevision string
}

func (s *Store) activateVerifiedGrant(ctx context.Context, c grantActivation, g verifiedGrant) (out AccountSnapshot, err error) {
	if g.payload == nil {
		return out, ErrUnavailable
	}
	defer func() { clear(g.payload.value); g.payload.value = nil }()
	if !validKey(c.Command) || g.provider != "openai" || g.issuer != CodexProfile().Issuer {
		return out, ErrUnavailable
	}
	if !validKey(g.subject) || !validKey(g.workspace) || len(g.payload.value) == 0 || len(g.payload.value) > 16384 {
		return out, ErrUnavailable
	}
	protected, err := protectCredential(g.payload.value)
	if err != nil {
		return out, ErrUnavailable
	}
	defer clear(protected)
	request, _ := json.Marshal(c)
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		// Activation commands are one-shot, including after restart. A lost response
		// is reconciled by Account; it never consumes a second grant on replay.
		if _, found, e := accountReplay(ctx, tx, c.Command, request); e != nil || found {
			return ErrConflict
		}
		old, e := activationAccount(ctx, tx, c)
		if e != nil {
			return e
		}
		if old.Revision != c.ExpectedRevision || old.AuthGeneration != c.AuthGeneration || old.CredentialRevision != c.CredentialRevision || old.Spec.Provider != g.provider {
			return ErrConflict
		}
		principal, e := bindGrantPrincipal(ctx, tx, old, g)
		if e != nil {
			return e
		}
		revision, e := newID("credential-")
		if e != nil {
			return ErrUnavailable
		}
		out = old
		out.Revision++
		out.AuthGeneration++
		out.PrincipalRef = principal
		// Verified workspace aliases share one resource key; refresh never changes it.
		out.Spec.QuotaGroup = canonicalQuotaGroup(g.provider, g.issuer, g.workspace)
		out.CredentialRevision = revision
		out.Spec.Auth = AuthReady
		out.Spec.Active = true // only a completed, explicit login/reconnect enables the grant
		// Login is the product's enable action. An unconfigured registration target
		// must not require the removed manual capacity form after authentication.
		if out.Spec.Concurrency == 0 {
			out.Spec.Concurrency = 1
			out.ConfigurationRevision++
		}
		if g.name != "" {
			out.Spec.Name = g.name
		}
		if _, e = tx.ExecContext(ctx, `INSERT INTO studio_credential_metadata VALUES(?,?,?,?,?)`, revision, old.ID, "oauth", principal, out.AuthGeneration); e != nil {
			return ErrUnavailable
		}
		if _, e = tx.ExecContext(ctx, `INSERT INTO studio_credentials VALUES(?,?,?)`, revision, old.ID, protected); e != nil {
			return ErrUnavailable
		}
		if e = saveAccount(ctx, tx, c.Command, request, out); e != nil {
			return e
		}
		_, e = tx.ExecContext(ctx, `DELETE FROM studio_credentials WHERE account=? AND revision<>?`, old.ID, revision)
		return e
	})
	if err != nil {
		return AccountSnapshot{}, err
	}
	return out, nil
}

// New login targets exist only in memory until verified activation commits.
// A cancelled or failed login leaves no account row or credential metadata.
func activationAccount(ctx context.Context, tx *sql.Tx, c grantActivation) (AccountSnapshot, error) {
	if c.Account != "" {
		return accountAt(ctx, tx, c.Account)
	}
	if c.ExpectedRevision != 0 || c.AuthGeneration != 0 || c.CredentialRevision != "" {
		return AccountSnapshot{}, ErrConflict
	}
	id, err := newID("account-")
	return AccountSnapshot{ID: AccountID(id), ConfigurationRevision: 1, Spec: AccountSpec{Provider: "openai", Name: "OpenAI 로그인 계정", Concurrency: 1}}, err
}

func bindGrantPrincipal(ctx context.Context, tx *sql.Tx, old AccountSnapshot, g verifiedGrant) (string, error) {
	var ref string
	var account AccountID
	err := tx.QueryRowContext(ctx, `SELECT ref,account FROM studio_principals WHERE provider=? AND issuer=? AND subject=? AND workspace=?`, g.provider, g.issuer, g.subject, g.workspace).Scan(&ref, &account)
	if err == nil {
		if account != old.ID || old.PrincipalRef != ref {
			return "", ErrConflict
		}
		return ref, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	if old.PrincipalRef != "" {
		return "", ErrConflict
	}
	ref, err = newID("principal-")
	if err != nil {
		return "", ErrUnavailable
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO studio_principals VALUES(?,?,?,?,?,?)`, ref, g.provider, g.issuer, g.subject, g.workspace, old.ID)
	if err != nil {
		return "", ErrConflict
	}
	return ref, nil
}

// discardAccountPayloads is transaction-local so lifecycle commands can fence
// authentication and dispose protected payloads atomically. Metadata stays.
func discardAccountPayloads(ctx context.Context, tx *sql.Tx, id AccountID) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM studio_credentials WHERE account=?`, id)
	return err
}
