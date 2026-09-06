package studio

import (
	"bytes"
	"context"
	"database/sql"
	"path/filepath"
	"testing"
)

func TestGrantMigrationPreservesLegacyBytes(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "migration.sqlite")
	db, s := openJournal(t, path)
	// Reconstruct the old credential table contract, with no migration metadata.
	_, err := db.Exec(`DROP TRIGGER studio_credentials_metadata; DROP TRIGGER studio_credential_metadata_no_delete; DROP TABLE studio_credential_metadata;
 CREATE TRIGGER studio_credentials_no_delete BEFORE DELETE ON studio_credentials BEGIN SELECT RAISE(ABORT,'immutable credential revision'); END;
 INSERT INTO studio_credentials VALUES('old-credential','unresolved-account',X'01020304');`)
	if err != nil {
		t.Fatal(err)
	}
	request := []byte(`{"Command":"old-command","ID":"","ExpectedRevision":0,"Spec":{"Provider":"openai","Name":"old","QuotaGroup":"org","Active":false,"Auth":"required","Models":["gpt-4.1-2025-04-14"],"Capabilities":null,"Priority":0,"Concurrency":0}}`)
	snapshot := []byte(`{"ID":"old-account","Revision":1,"Spec":{"Provider":"openai","Name":"old","QuotaGroup":"org","Active":false,"Auth":"required","Models":["gpt-4.1-2025-04-14"],"Capabilities":null,"Priority":0,"Concurrency":0},"CredentialRevision":"missing-credential"}`)
	_, err = db.Exec(`INSERT INTO studio_accounts VALUES('old-account',1,'old-command',?,?)`, request, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	s.Shutdown()
	db.Close()
	db, s = openJournal(t, path)
	var gotRequest, gotSnapshot []byte
	if err = db.QueryRow(`SELECT request,snapshot FROM studio_accounts WHERE command='old-command'`).Scan(&gotRequest, &gotSnapshot); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(request, gotRequest) || !bytes.Equal(snapshot, gotSnapshot) {
		t.Fatal("migration rewrote historical bytes")
	}
	old, err := s.Account(ctx, "old-account")
	if err != nil || old.PrincipalRef != "" || old.CredentialRevision != "missing-credential" {
		t.Fatal("unresolved identity changed", err)
	}
	replay, err := s.PublishAccount(ctx, AccountCommand{Command: "old-command", Spec: old.Spec})
	if err != nil || replay.ID != old.ID {
		t.Fatal("legacy replay", err)
	}
	assertLegacyPayloadDisposal(t, db, s, path)
}

func assertLegacyPayloadDisposal(t *testing.T, db *sql.DB, s *Store, path string) {
	t.Helper()
	ctx := context.Background()
	var cipher []byte
	var err error
	if err = db.QueryRow(`SELECT protected FROM studio_credentials WHERE revision='old-credential'`).Scan(&cipher); err != nil || !bytes.Equal(cipher, []byte{1, 2, 3, 4}) {
		t.Fatal("legacy ciphertext changed", err)
	}
	if err = s.transaction(ctx, func(tx *sql.Tx) error { return discardAccountPayloads(ctx, tx, "unresolved-account") }); err != nil {
		t.Fatal(err)
	}
	db.Close()
	db, _ = openJournal(t, path)
	var kind string
	if err = db.QueryRow(`SELECT kind FROM studio_credential_metadata WHERE revision='old-credential'`).Scan(&kind); err != nil || kind != "legacy" {
		t.Fatal("discard lost reference", err)
	}
	if _, err = db.Exec(`DELETE FROM studio_credential_metadata`); err == nil {
		t.Fatal("deleted immutable metadata")
	}
}
