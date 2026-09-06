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

func TestBindPreparedGrantRejectsLegacyReadyWithoutChangingHistory(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "legacy.sqlite")
	db, s := openJournal(t, path)
	request := []byte(`{"Command":"legacy"}`)
	snapshot := []byte(`{"ID":"legacy-account","Revision":1,"Spec":{"Provider":"openai","Name":"old","QuotaGroup":"org","Active":true,"Auth":"ready","Models":["gpt-4.1-2025-04-14"]},"CredentialRevision":"legacy-credential"}`)
	if _, err := db.Exec(`INSERT INTO studio_accounts VALUES('legacy-account',1,'legacy',?,?); INSERT INTO studio_credentials VALUES('legacy-credential','legacy-account',X'01020304')`, request, snapshot); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		a, err := s.Account(ctx, "legacy-account")
		if err != nil || !a.Spec.Active || a.Spec.Auth != AuthReady || a.CredentialRevision != "legacy-credential" {
			t.Fatalf("legacy readback: %+v %v", a, err)
		}
		binding, err := s.BindPreparedGrant(ctx, a)
		if !errors.Is(err, ErrConflict) || binding != (GrantBinding{}) {
			t.Errorf("legacy authorized: %+v %v", binding, err)
		}
		assertLegacyBindingHistory(t, db, request, snapshot)
		s.Shutdown()
		if err = db.Close(); err != nil {
			t.Fatal(err)
		}
		db, s = openJournal(t, path)
	}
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
	var kind string
	if err = db.QueryRow(`SELECT kind FROM studio_credential_metadata WHERE revision='legacy-credential'`).Scan(&kind); err != nil || kind != "legacy" {
		t.Fatal("legacy metadata changed", err)
	}
	var count int
	if err = db.QueryRow(`SELECT count(*) FROM studio_refresh_claims`).Scan(&count); err != nil || count != 0 {
		t.Fatal("binding created refresh claim", err)
	}
}
