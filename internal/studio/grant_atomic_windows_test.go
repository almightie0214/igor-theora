package studio

import (
	"context"
	"path/filepath"
	"testing"
)

func TestGrantActivationRollback(t *testing.T) {
	ctx := context.Background()
	db, s := openJournal(t, filepath.Join(t.TempDir(), "atomic.sqlite"))
	a, err := s.PublishAccount(ctx, AccountCommand{Command: "create", Spec: AccountSpec{Provider: "openai", Name: "one", QuotaGroup: "org", Auth: AuthRequired, Models: []string{"gpt-4.1-2025-04-14"}}})
	if err != nil {
		t.Fatal(err)
	}
	a, err = s.activateVerifiedGrant(ctx, activationFor(a, "first"), fixtureGrant("subject"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`CREATE TRIGGER fail_activation BEFORE INSERT ON studio_accounts WHEN NEW.command='fail' BEGIN SELECT RAISE(ABORT,'fixture failure'); END;`); err != nil {
		t.Fatal(err)
	}
	if _, err = s.activateVerifiedGrant(ctx, activationFor(a, "fail"), fixtureGrant("subject")); err == nil {
		t.Fatal("injected failure ignored")
	}
	got, err := s.Account(ctx, a.ID)
	if err != nil || got.Revision != a.Revision || got.CredentialRevision != a.CredentialRevision {
		t.Fatal("failed activation changed account", err)
	}
	var count int
	if err = db.QueryRow(`SELECT count(*) FROM studio_credentials WHERE account=?`, a.ID).Scan(&count); err != nil || count != 1 {
		t.Fatal("payload rollback", err)
	}
	if err = db.QueryRow(`SELECT count(*) FROM studio_credential_metadata WHERE account=?`, a.ID).Scan(&count); err != nil || count != 1 {
		t.Fatal("metadata rollback", err)
	}
}
