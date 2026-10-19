package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
)

func TestAssistantChatLookup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "core.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	other, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := other.Close(); err != nil {
			t.Error(err)
		}
	})
	// A write attempt must fail immediately rather than wait for the other writer.
	if _, err := s.db.Exec("PRAGMA busy_timeout=0"); err != nil {
		t.Fatal(err)
	}
	var want int64
	for _, tc := range []struct {
		name   string
		create bool
		locked bool
	}{
		{"missing", true, false},
		{"existing", false, false},
		{"writer_locked", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var before, after int
			if err := other.db.QueryRow("PRAGMA data_version").Scan(&before); err != nil {
				t.Fatal(err)
			}
			var tx *sql.Tx
			if tc.locked {
				tx, err = other.db.Begin()
				if err != nil {
					t.Fatal(err)
				}
				defer tx.Rollback()
				if _, err := tx.Exec("UPDATE design_chats SET id=id WHERE kind='assistant'"); err != nil {
					t.Fatal(err)
				}
			}
			id, err := s.AssistantChat(context.Background(), designAt())
			if tx != nil {
				if err := tx.Rollback(); err != nil {
					t.Fatal(err)
				}
			}
			if err != nil || id <= 0 {
				t.Fatal(id, err)
			}
			if tc.create {
				want = id
			}
			if id != want {
				t.Fatalf("chat id = %d, want %d", id, want)
			}
			var count int
			if err := other.db.QueryRow("SELECT count(*) FROM design_chats WHERE kind='assistant'").Scan(&count); err != nil || count != 1 {
				t.Fatal(count, err)
			}
			if err := other.db.QueryRow("PRAGMA data_version").Scan(&after); err != nil {
				t.Fatal(err)
			}
			if (after != before) != tc.create {
				t.Fatalf("data_version %d -> %d, want commit = %t", before, after, tc.create)
			}
		})
	}
}
