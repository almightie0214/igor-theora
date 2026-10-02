package studio

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
)

// Seed an immutable historical receipt, without rewriting any current row.
func seedHistoricalAccountRequest(ctx context.Context, s *Store, c OperatorAccountCommand, request []byte) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		a := AccountSnapshot{ID: "account-historical", Revision: 1, Spec: AccountSpec{Name: c.Name, Provider: "openai", Auth: AuthRequired}}
		if c.ID != "" {
			var err error
			a, err = accountAt(ctx, tx, c.ID)
			if err != nil {
				return err
			}
			a.Revision++
		}
		return s.saveAccount(ctx, tx, c.Command, request, a)
	})
}

func TestAccountRequestDiscriminators(t *testing.T) {
	for _, operation := range []string{"create", "rename", "disable", "disconnect"} {
		for _, historical := range []bool{false, true} {
			name := operation + "/current"
			if historical {
				name = operation + "/historical"
			}
			t.Run(name, func(t *testing.T) {
				ctx := context.Background()
				path := filepath.Join(t.TempDir(), "accounts.sqlite")
				db, s := openJournal(t, path)
				c := OperatorAccountCommand{Command: "target", Name: "primary"}
				if operation != "create" {
					a, err := s.CreateOAuthAccount(ctx, OperatorAccountCommand{Command: "setup", Name: "initial"})
					if err != nil {
						t.Fatal(err)
					}
					c.ID, c.ExpectedRevision = a.ID, a.Revision
				}
				lc := AccountLifecycleCommand{Command: c.Command, ID: c.ID, ExpectedRevision: c.ExpectedRevision, Action: operation}
				kind := "operator-account"
				var request any = struct {
					Kind    string
					Create  bool
					Command OperatorAccountCommand
				}{kind, operation == "create", c}
				if operation == "disable" || operation == "disconnect" {
					kind = "account-lifecycle"
					request = struct {
						Kind    string
						Command AccountLifecycleCommand
					}{kind, lc}
				}
				want, err := json.Marshal(request)
				if err != nil {
					t.Fatal(err)
				}
				invoke := func() (OperatorAccount, error) {
					switch operation {
					case "create":
						return s.CreateOAuthAccount(ctx, c)
					case "rename":
						return s.RenameAccount(ctx, c)
					default:
						return s.AccountLifecycle(ctx, lc)
					}
				}
				var first OperatorAccount
				if historical {
					want = bytes.Replace(want, []byte(kind), []byte(kind+"-v1"), 1)
					err = seedHistoricalAccountRequest(ctx, s, c, want)
				} else {
					first, err = invoke()
				}
				if err != nil {
					t.Fatal(err)
				}
				before, err := s.OperatorAccounts(ctx)
				if err != nil {
					t.Fatal(err)
				}
				if err = db.Close(); err != nil {
					t.Fatal(err)
				}
				db, s = openJournal(t, path)
				for range 2 {
					again, err := invoke()
					if historical {
						if !errors.Is(err, ErrConflict) {
							t.Fatalf("historical replay: %v", err)
						}
					} else if err != nil || again != first {
						t.Fatalf("current replay = %+v, %v; want %+v", again, err, first)
					}
				}
				assertAccountRequestUnchanged(t, ctx, db, s, c.Command, want, before)
			})
		}
	}
}

func assertAccountRequestUnchanged(t *testing.T, ctx context.Context, db *sql.DB, s *Store, command string, want []byte, before []OperatorAccount) {
	t.Helper()
	var stored []byte
	if err := db.QueryRowContext(ctx, `SELECT request FROM studio_accounts WHERE command=?`, command).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(stored, want) {
		t.Fatalf("stored request = %s; want %s", stored, want)
	}
	after, err := s.OperatorAccounts(ctx)
	if err != nil || len(after) != len(before) || after[0] != before[0] {
		t.Fatalf("replay changed accounts: before=%+v after=%+v err=%v", before, after, err)
	}
}
