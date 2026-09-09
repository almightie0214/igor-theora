package studio

import (
	"context"
	"path/filepath"
	"testing"
)

func TestOAuthOperationsRequiresVerifiedAccount(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "ops.sqlite"))
	ctx := context.Background()
	a, err := s.CreateOAuthAccount(ctx, OperatorAccountCommand{Command: "create-ops", Name: "ops"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.ConfigureOAuthOperations(ctx, OperatorAccountCommand{Command: "ops", ID: a.ID, ExpectedRevision: a.Revision}, 2, 10); err == nil {
		t.Fatal("unverified target configured")
	}
}
