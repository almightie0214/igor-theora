package studio

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
)

func fixtureGrant(subject string) verifiedGrant {
	return verifiedGrant{provider: "openai", issuer: CodexProfile().Issuer, subject: subject, workspace: "workspace", payload: NewCredentialInput([]byte(`{"access_token":"fixture-access","refresh_token":"fixture-refresh"}`))}
}
func activationFor(a AccountSnapshot, command string) grantActivation {
	return grantActivation{Command: command, Account: a.ID, ExpectedRevision: a.Revision, AuthGeneration: a.AuthGeneration, CredentialRevision: a.CredentialRevision}
}

func TestVerifiedGrantIdentityAndDisposal(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "grants.sqlite")
	db, s := openJournal(t, path)
	create := func(name string) AccountSnapshot {
		a, e := s.PublishAccount(ctx, AccountCommand{Command: name, Spec: AccountSpec{Provider: "openai", Name: name, QuotaGroup: "org", Auth: AuthRequired, Active: true, Models: []string{"gpt-4.1-2025-04-14"}}})
		if e != nil {
			t.Fatal(e)
		}
		return a
	}
	a, b := create("one"), create("two")
	command := activationFor(a, "activate-one")
	g := fixtureGrant("subject-one")
	a, err := s.activateVerifiedGrant(ctx, command, g)
	if err != nil || a.PrincipalRef == "" || a.AuthGeneration != 1 || a.ConfigurationRevision != 1 || len(g.payload.value) != 0 {
		t.Fatalf("activation: %+v %v", a, err)
	}
	if _, err = s.activateVerifiedGrant(ctx, command, fixtureGrant("subject-one")); !errors.Is(err, ErrConflict) {
		t.Fatalf("replay: %v", err)
	}
	if _, err = s.activateVerifiedGrant(ctx, activationFor(b, "duplicate"), fixtureGrant("subject-one")); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate: %v", err)
	}
	if _, err = s.activateVerifiedGrant(ctx, activationFor(a, "swap"), fixtureGrant("subject-two")); !errors.Is(err, ErrConflict) {
		t.Fatalf("swap: %v", err)
	}
	b, err = s.activateVerifiedGrant(ctx, activationFor(b, "activate-two"), fixtureGrant("subject-two"))
	if err != nil || a.ID == b.ID || a.PrincipalRef == b.PrincipalRef {
		t.Fatalf("two accounts: %v", err)
	}
	if a.Spec.QuotaGroup != b.Spec.QuotaGroup || a.Spec.QuotaGroup == "org" {
		t.Fatal("verified workspace aliases did not share canonical quota")
	}
	assertGrantReconnect(t, db, s, path, a)
}

func assertGrantReconnect(t *testing.T, db *sql.DB, s *Store, path string, a AccountSnapshot) {
	t.Helper()
	ctx := context.Background()
	var err error
	old := a.CredentialRevision
	a, err = s.activateVerifiedGrant(ctx, activationFor(a, "reconnect"), fixtureGrant("subject-one"))
	if err != nil || a.AuthGeneration != 2 || a.ConfigurationRevision != 1 {
		t.Fatalf("reconnect: %v", err)
	}
	var count int
	if err = db.QueryRow(`SELECT count(*) FROM studio_credentials WHERE revision=?`, old).Scan(&count); err != nil || count != 0 {
		t.Fatal("old payload retained", err)
	}
	if err = db.QueryRow(`SELECT count(*) FROM studio_credential_metadata WHERE revision=?`, old).Scan(&count); err != nil || count != 1 {
		t.Fatal("metadata lost", err)
	}
	db.Close()
	db, s = openJournal(t, path)
	got, err := s.Account(ctx, a.ID)
	if err != nil || got.PrincipalRef != a.PrincipalRef || got.CredentialRevision != a.CredentialRevision {
		t.Fatal("reopen", err)
	}
	assertGrantReadbackAndRevoke(t, db, s, got)
}

func assertGrantReadbackAndRevoke(t *testing.T, db *sql.DB, s *Store, got AccountSnapshot) {
	t.Helper()
	ctx := context.Background()
	a := got
	var err error
	var count int
	var cipher []byte
	if err = db.QueryRow(`SELECT protected FROM studio_credentials WHERE revision=?`, a.CredentialRevision).Scan(&cipher); err != nil {
		t.Fatal(err)
	}
	plain, err := unprotectCredential(cipher)
	if err != nil || !bytes.Contains(plain, []byte("fixture-refresh")) {
		t.Fatal("grant readback", err)
	}
	clear(plain)
	raw, _ := json.Marshal(got)
	if bytes.Contains(raw, []byte("fixture-access")) || bytes.Contains(raw, []byte("subject-one")) {
		t.Fatal("public secret/identity leak")
	}
	spec := got.Spec
	spec.Auth = AuthRevoked
	revoked, err := s.PublishAccount(ctx, AccountCommand{Command: "revoke", ID: got.ID, ExpectedRevision: got.Revision, Spec: spec})
	if err != nil || revoked.AuthGeneration != 3 {
		t.Fatal("revoke", err)
	}
	if _, err = s.activateVerifiedGrant(ctx, activationFor(got, "late"), fixtureGrant("subject-one")); !errors.Is(err, ErrConflict) {
		t.Fatal("late activation", err)
	}
	if err = db.QueryRow(`SELECT count(*) FROM studio_credentials WHERE account=?`, a.ID).Scan(&count); err != nil || count != 0 {
		t.Fatal("revoked payload retained", err)
	}
}

func TestMetadataCannotActivateCredential(t *testing.T) {
	ctx := context.Background()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "auth.sqlite"))
	a, err := s.PublishAccount(ctx, AccountCommand{Command: "create", Spec: AccountSpec{Provider: "openai", Name: "primary", QuotaGroup: "org", Auth: AuthRequired, Models: []string{"gpt-4.1-2025-04-14"}}})
	if err != nil {
		t.Fatal(err)
	}
	a, err = s.ReplaceCredential(ctx, a.ID, a.Revision, NewCredentialInput([]byte("fixture-secret")))
	if err != nil {
		t.Fatal(err)
	}
	spec := a.Spec
	spec.Auth = AuthReady
	if _, err = s.PublishAccount(ctx, AccountCommand{Command: "bypass", ID: a.ID, ExpectedRevision: a.Revision, Spec: spec}); !errors.Is(err, ErrConflict) {
		t.Fatalf("metadata activated unverified credential: %v", err)
	}
}
