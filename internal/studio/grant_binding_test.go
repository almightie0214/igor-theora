package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
)

func TestBindPreparedGrantRejectsUnverifiedStorageWithoutRepair(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "legacy.sqlite")
	db, s := openJournal(t, path)
	request := []byte(`{"Command":"legacy"}`)
	snapshot := []byte(`{"ID":"legacy-account","Revision":1,"Spec":{"Provider":"openai","Name":"old","QuotaGroup":"org","Active":true,"Auth":"ready","Models":["gpt-4.1-2025-04-14"]},"CredentialRevision":"legacy-credential"}`)
	if _, err := db.Exec(`INSERT INTO studio_accounts VALUES('legacy-account',1,'legacy',?,?); INSERT INTO studio_credentials VALUES('legacy-credential','legacy-account',X'01020304')`, request, snapshot); err != nil {
		t.Fatal(err)
	}
	a, err := s.Account(ctx, "legacy-account")
	if err != nil {
		t.Fatal(err)
	}
	if binding, err := s.BindPreparedGrant(ctx, a); !errors.Is(err, ErrConflict) || binding != (GrantBinding{}) {
		t.Fatal("unverified authority accepted", err)
	}
	assertLegacyBindingHistory(t, db, request, snapshot)
	s.Shutdown()
	if _, err = OpenStore(ctx, db); err == nil {
		t.Fatal("unverified credential layout repaired on reopen")
	}
	assertLegacyBindingHistory(t, db, request, snapshot)
}

func assertLegacyBindingHistory(t *testing.T, db *sql.DB, request, snapshot []byte) {
	t.Helper()
	var err error
	var gotRequest, gotSnapshot, cipher []byte
	if err = db.QueryRow(`SELECT request,snapshot FROM studio_accounts WHERE command='legacy'`).Scan(&gotRequest, &gotSnapshot); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(request, gotRequest) || !bytes.Equal(snapshot, gotSnapshot) || sha256.Sum256(snapshot) != sha256.Sum256(gotSnapshot) {
		t.Fatal("historical bytes/digest changed")
	}
	if err = db.QueryRow(`SELECT protected FROM studio_credentials WHERE revision='legacy-credential'`).Scan(&cipher); err != nil || !bytes.Equal(cipher, []byte{1, 2, 3, 4}) {
		t.Fatal("legacy payload changed", err)
	}
	var count int
	if err = db.QueryRow(`SELECT count(*) FROM studio_credential_metadata`).Scan(&count); err != nil || count != 0 {
		t.Fatal("implicit metadata created", err)
	}
	if err = db.QueryRow(`SELECT count(*) FROM studio_refresh_claims`).Scan(&count); err != nil || count != 0 {
		t.Fatal("binding created refresh claim", err)
	}
}
