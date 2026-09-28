package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestOAuthOperationsReplayPreservesBindingAndHistory(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "operations.sqlite")
	db, s := openJournal(t, path)
	before, _ := observedAccount(t, s, "operations")
	c := OperatorAccountCommand{Command: "operations", ID: before.ID, ExpectedRevision: before.Revision}
	receipt, err := s.ConfigureOAuthOperations(ctx, c, 1, 42)
	if err != nil || receipt.Priority != 42 {
		t.Fatal(receipt, err)
	}
	assertOperationsBindingHistory(t, db, s, before)
	db.Close()
	_, s = openJournal(t, path)
	again, err := s.ConfigureOAuthOperations(ctx, c, 1, 42)
	if err != nil || again != receipt {
		t.Fatal("reopen replay", err)
	}
	if again, err = s.ConfigureOAuthOperations(ctx, c, 2, 42); err != nil || again != receipt {
		t.Fatal("removed concurrency changed replay", err)
	}
	c.Command = "stale"
	if _, err = s.ConfigureOAuthOperations(ctx, c, 1, 42); !errors.Is(err, ErrConflict) {
		t.Fatal("stale mutation", err)
	}
	assertOperationsDisableSafety(t, s, receipt)
}

func assertOperationsBindingHistory(t *testing.T, db *sql.DB, s *Store, before AccountSnapshot) {
	t.Helper()
	after, err := s.Account(context.Background(), before.ID)
	if err != nil || after.CredentialRevision != before.CredentialRevision || after.PrincipalRef != before.PrincipalRef || after.AuthGeneration != before.AuthGeneration || after.Spec.QuotaGroup != before.Spec.QuotaGroup {
		t.Fatal("binding rewritten", err)
	}
	var history []byte
	if err = db.QueryRow(`SELECT snapshot FROM studio_accounts WHERE id=? AND revision=?`, before.ID, before.Revision).Scan(&history); err != nil {
		t.Fatal(err)
	}
	var prior AccountSnapshot
	if err = json.Unmarshal(history, &prior); err != nil || prior.Spec.Priority != before.Spec.Priority {
		t.Fatal("history changed", err)
	}
}

func assertOperationsDisableSafety(t *testing.T, s *Store, before OperatorAccount) {
	t.Helper()
	ctx := context.Background()
	disabled, err := s.AccountLifecycle(ctx, AccountLifecycleCommand{Command: "disable-operations", ID: before.ID, ExpectedRevision: before.Revision, Action: "disable"})
	if err != nil || disabled.Active || disabled.CredentialRevision != before.CredentialRevision {
		t.Fatal("disable lost identity", err)
	}
	replacement := fixtureGrant("different-principal")
	latest, _ := s.Account(ctx, before.ID)
	if _, err = s.activateVerifiedGrant(ctx, activationFor(latest, "move-principal"), replacement); !errors.Is(err, ErrConflict) {
		t.Fatal("principal moved", err)
	}
	accounts, err := s.OperatorAccounts(ctx)
	raw, _ := json.Marshal(accounts)
	if err != nil || strings.Contains(string(raw), "fixture-access") || strings.Contains(string(raw), "fixture-refresh") {
		t.Fatal("secret read-back")
	}
}
