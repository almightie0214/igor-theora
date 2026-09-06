package studio

import (
	"bytes"
	"context"
	"database/sql"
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
	secret := []byte("test-only-private-key-not-for-provider")
	input := NewCredentialInput(secret)
	formatted := fmt.Sprintf("%v %+v %#v", input, input, input)
	raw, _ := json.Marshal(input)
	if bytes.Contains([]byte(formatted), secret) || bytes.Contains(raw, secret) {
		t.Fatal("input exposed")
	}
	a, err = s.ReplaceCredential(ctx, a.ID, a.Revision, input)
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

func TestRevokedCredentialRequiresReplacement(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "revocation.sqlite")
	db, s := openJournal(t, path)
	a, err := s.PublishAccount(ctx, AccountCommand{Command: "create", Spec: AccountSpec{Provider: "openai", Name: "primary", QuotaGroup: "org", Auth: AuthRequired, Models: []string{"gpt-4.1-2025-04-14"}}})
	if err != nil {
		t.Fatal(err)
	}
	a, err = s.ReplaceCredential(ctx, a.ID, a.Revision, NewCredentialInput([]byte("test-only-old-key")))
	if err != nil {
		t.Fatal(err)
	}
	a = publishTestAuth(t, s, a, "ready", AuthReady)
	a = publishTestAuth(t, s, a, "revoke", AuthRevoked)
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
	replacement, err := s.ReplaceCredential(ctx, a.ID, a.Revision, NewCredentialInput([]byte("test-only-new-key")))
	if err != nil || replacement.Spec.Auth != AuthRequired || replacement.CredentialRevision == a.CredentialRevision {
		t.Fatalf("replacement: %+v %v", replacement, err)
	}
	ready := publishTestAuth(t, s, replacement, "replacement-ready", AuthReady)
	if ready.CredentialRevision != replacement.CredentialRevision {
		t.Fatal("ready changed credential binding")
	}
}

func publishTestAuth(t *testing.T, s *Store, a AccountSnapshot, command string, auth AuthState) AccountSnapshot {
	t.Helper()
	spec := a.Spec
	spec.Auth = auth
	// Legacy ready fixtures preserve historical admission, not a production activation API.
	if auth == AuthReady {
		a.Revision++
		a.Spec = spec
		err := s.transaction(context.Background(), func(tx *sql.Tx) error {
			return saveAccount(context.Background(), tx, command, []byte(`{}`), a)
		})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	out, err := s.PublishAccount(context.Background(), AccountCommand{Command: command, ID: a.ID, ExpectedRevision: a.Revision, Spec: spec})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func assertCredentialEnvironment(t *testing.T, secret []byte) {
	t.Helper()
	for _, e := range os.Environ() {
		if bytes.Contains([]byte(e), secret) {
			t.Fatal("environment exposed credential")
		}
	}
}
