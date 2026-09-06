package studio

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestAccountsReopenAndImmutableQuota(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "registry.sqlite")
	db, s := openJournal(t, path)
	spec := AccountSpec{Provider: "openai", Name: "primary", QuotaGroup: "organization-1", Active: true, Auth: AuthRequired, Models: []string{"gpt-4.1-2025-04-14"}, Concurrency: 2}
	a, err := s.PublishAccount(ctx, AccountCommand{Command: "create", Spec: spec})
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.PublishAccount(ctx, AccountCommand{Command: "create", Spec: spec})
	if err != nil || again.ID != a.ID {
		t.Fatalf("replay: %+v %v", again, err)
	}
	spec.QuotaGroup = "organization-2"
	if _, err = s.PublishAccount(ctx, AccountCommand{Command: "move", ID: a.ID, ExpectedRevision: 1, Spec: spec}); !errors.Is(err, ErrConflict) {
		t.Fatalf("quota move: %v", err)
	}
	spec.QuotaGroup = "organization-1"
	spec.Active = false
	b, err := s.PublishAccount(ctx, AccountCommand{Command: "disable", ID: a.ID, ExpectedRevision: 1, Spec: spec})
	if err != nil || b.Revision != 2 {
		t.Fatalf("disable: %+v %v", b, err)
	}
	if _, err = s.PublishAccount(ctx, AccountCommand{Command: "stale", ID: a.ID, ExpectedRevision: 1, Spec: spec}); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale: %v", err)
	}
	if _, err = db.Exec(`DELETE FROM studio_accounts`); err == nil {
		t.Fatal("deleted history")
	}
	db.Close()
	_, s = openJournal(t, path)
	got, err := s.Account(ctx, a.ID)
	if err != nil || got.Revision != 2 || got.Spec.Active || got.Spec.QuotaGroup != "organization-1" {
		t.Fatalf("reopen: %+v %v", got, err)
	}
	raw, _ := json.Marshal(got)
	if strings.Contains(string(raw), "secret") {
		t.Fatal("unexpected secret field")
	}
}
