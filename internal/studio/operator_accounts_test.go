package studio

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func TestOperatorAccountsCommands(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "operator.sqlite")
	db, s := openJournal(t, path)
	c := OperatorAccountCommand{Command: "create", Name: "primary"}
	a, err := s.CreateOAuthAccount(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if a.Auth != AuthRequired || a.Workspace != "" {
		t.Fatal(a)
	}
	c.ID, c.ExpectedRevision, c.Command, c.Name = a.ID, a.Revision, "rename", "secondary"
	b, err := s.RenameAccount(ctx, c)
	if err != nil || b.Name != "secondary" {
		t.Fatal(b, err)
	}
	db.Close()
	_, s = openJournal(t, path)
	again, err := s.RenameAccount(ctx, c)
	if err != nil || again != b {
		t.Fatal(again, err)
	}
	c.Name = "changed"
	if _, err = s.RenameAccount(ctx, c); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	list, err := s.OperatorAccounts(ctx)
	if err != nil || len(list) != 1 || list[0] != b {
		t.Fatal(list, err)
	}
}
