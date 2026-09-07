package studio

import (
	"bytes"
	"context"

	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestCredentialWriteOnlyReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "credentials.sqlite")
	db, s := openJournal(t, path)
	a, err := s.PublishAccount(ctx, AccountCommand{Command: "create", Spec: AccountSpec{Provider: "openai", Name: "primary", QuotaGroup: "org", Auth: AuthRequired, Models: []string{"gpt-4.1-2025-04-14"}}})
	if err != nil {
		t.Fatal(err)
	}
	secret := []byte(`{"access_token":"test-only-private-not-for-provider","refresh_token":"fixture"}`)
	input := NewCredentialInput(secret)
	formatted := fmt.Sprintf("%v %+v %#v", input, input, input)
	raw, _ := json.Marshal(input)
	if bytes.Contains([]byte(formatted), secret) || bytes.Contains(raw, secret) {
		t.Fatal("input exposed")
	}
	grant := fixtureGrant("credential-subject")
	grant.payload = input
	a, err = s.activateVerifiedGrant(ctx, activationFor(a, "activate"), grant)
	if err != nil || a.CredentialRevision == "" || len(input.value) != 0 {
		t.Fatalf("replace: %v", err)
	}
	db.Close()
	db, s = openJournal(t, path)
	got, err := s.Account(ctx, a.ID)
	if err != nil || got.CredentialRevision != a.CredentialRevision {
		t.Fatalf("reopen: %v", err)
	}
	var encrypted []byte
	if err = db.QueryRow(`SELECT protected FROM studio_credentials WHERE revision=?`, a.CredentialRevision).Scan(&encrypted); err != nil {
		t.Fatal(err)
	}
	blob := windows.DataBlob{Size: uint32(len(encrypted)), Data: &encrypted[0]}
	var plain windows.DataBlob
	if err = windows.CryptUnprotectData(&blob, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &plain); err != nil {
		t.Fatal(err)
	}
	recovered := unsafe.Slice(plain.Data, int(plain.Size))
	equal := bytes.Equal(recovered, secret)
	clear(recovered)
	windows.LocalFree(windows.Handle(unsafe.Pointer(plain.Data)))
	if !equal {
		t.Fatal("OS facility did not preserve credential")
	}
	raw, _ = json.Marshal(got)
	if bytes.Contains(raw, secret) {
		t.Fatal("query exposed credential")
	}
	assertCredentialEnvironment(t, secret)
	db.Close()
	raw, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, secret) {
		t.Fatal("database contains plaintext")
	}
}

func TestCredentialMetadataExplicitOAuthReopen(t *testing.T) {
	_, s, account := bindingFixture(t)
	var kind, principal string
	var generation uint64
	if err := s.db.QueryRow(`SELECT kind,principal,generation FROM studio_credential_metadata WHERE revision=?`, account.CredentialRevision).Scan(&kind, &principal, &generation); err != nil || kind != "oauth" || principal != account.PrincipalRef || generation != account.AuthGeneration {
		t.Fatal("missing explicit OAuth metadata", err)
	}
	s.Shutdown()
	reopened, err := OpenStore(context.Background(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.BindPreparedGrant(context.Background(), account); err != nil {
		t.Fatal("current explicit metadata rejected", err)
	}
}

func TestRevokedCredentialRequiresVerifiedReconnect(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "revocation.sqlite")
	db, s := openJournal(t, path)
	a, err := s.PublishAccount(ctx, AccountCommand{Command: "create", Spec: AccountSpec{Provider: "openai", Name: "primary", QuotaGroup: "org", Auth: AuthRequired, Models: []string{"gpt-4.1-2025-04-14"}}})
	if err != nil {
		t.Fatal(err)
	}
	a, err = s.activateVerifiedGrant(ctx, activationFor(a, "activate"), fixtureGrant("revocation-subject"))
	if err != nil {
		t.Fatal(err)
	}
	revokedSpec := a.Spec
	revokedSpec.Auth = AuthRevoked
	a, err = s.PublishAccount(ctx, AccountCommand{Command: "revoke", ID: a.ID, ExpectedRevision: a.Revision, Spec: revokedSpec})
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	_, s = openJournal(t, path)
	for _, auth := range []AuthState{AuthRequired, AuthReady} {
		spec := a.Spec
		spec.Auth = auth
		_, err = s.PublishAccount(ctx, AccountCommand{Command: string(auth) + "-bypass", ID: a.ID, ExpectedRevision: a.Revision, Spec: spec})
		if !errors.Is(err, ErrConflict) {
			t.Fatalf("revoked -> %s bypass: %v", auth, err)
		}
	}
	got, err := s.Account(ctx, a.ID)
	if err != nil || got.Spec.Auth != AuthRevoked || got.Revision != a.Revision || got.CredentialRevision != a.CredentialRevision {
		t.Fatalf("rejected transition changed snapshot: %+v %v", got, err)
	}
	replacement, err := s.activateVerifiedGrant(ctx, activationFor(a, "reconnect"), fixtureGrant("revocation-subject"))
	if err != nil || replacement.Spec.Auth != AuthReady || replacement.CredentialRevision == a.CredentialRevision {
		t.Fatalf("replacement: %+v %v", replacement, err)
	}
}

func assertCredentialEnvironment(t *testing.T, secret []byte) {
	t.Helper()
	for _, e := range os.Environ() {
		if bytes.Contains([]byte(e), secret) {
			t.Fatal("environment exposed credential")
		}
	}
}
