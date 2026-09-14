package schemacheck

import (
	"context"
	"database/sql"
	"strings"
	"testing"
)

const testDDL = `CREATE TABLE records(id TEXT PRIMARY KEY, payload BLOB NOT NULL);
CREATE INDEX records_payload ON records(payload);
CREATE TRIGGER records_no_update BEFORE UPDATE ON records BEGIN SELECT RAISE(ABORT,'immutable'); END;`

func TestVerifyDetectsPhysicalChangesWithoutRepair(t *testing.T) {
	for _, tc := range []struct {
		name, change string
	}{
		{"column", "ALTER TABLE records ADD COLUMN unexpected TEXT"},
		{"index", "DROP INDEX records_payload"},
		{"trigger", "DROP TRIGGER records_no_update"},
		{"constraint", "DROP TRIGGER records_no_update; CREATE TRIGGER records_no_update BEFORE UPDATE ON records BEGIN SELECT 1; END;"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := schemaDatabase(t)
			if _, err := db.Exec(tc.change); err != nil {
				t.Fatal(err)
			}
			var before string
			if err := db.QueryRow("SELECT group_concat(sql,'|') FROM sqlite_master WHERE sql IS NOT NULL").Scan(&before); err != nil {
				t.Fatal(err)
			}
			tx, err := db.Begin()
			if err != nil {
				t.Fatal(err)
			}
			if err := New(testDDL).Verify(context.Background(), tx); err == nil {
				t.Error("changed schema accepted")
			}
			if err := tx.Commit(); err != nil {
				t.Fatal(err)
			}
			var after, payload string
			if err := db.QueryRow("SELECT group_concat(sql,'|') FROM sqlite_master WHERE sql IS NOT NULL").Scan(&after); err != nil || after != before {
				t.Fatal("validation changed physical storage", err)
			}
			if err := db.QueryRow("SELECT payload FROM records WHERE id='pending'").Scan(&payload); err != nil || payload != "unsettled" {
				t.Fatal("validation changed pending evidence", err)
			}
		})
	}
}

func TestVerifyAllowsIndependentStorageAndNormalizesCheckoutEndings(t *testing.T) {
	db := schemaDatabase(t)
	if _, err := db.Exec("CREATE TABLE other_owner(id TEXT)"); err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err := New(strings.ReplaceAll(testDDL, "\n", "\r\n")).Verify(context.Background(), tx); err != nil {
		t.Fatal(err)
	}
	if err := New("").Verify(context.Background(), tx); err == nil {
		t.Fatal("empty declaration accepted")
	}
}

func TestVerifyPreservesSQLLiteralValues(t *testing.T) {
	db := schemaDatabase(t)
	ddl := "CREATE TABLE literal(value TEXT CHECK(value != 'a\nb'))"
	if _, err := db.Exec(strings.ReplaceAll(ddl, "\n", "\r\n")); err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err := New(ddl).Verify(context.Background(), tx); err == nil {
		t.Fatal("changed SQL constraint literal accepted")
	}
}

func schemaDatabase(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(testDDL + "INSERT INTO records VALUES('pending','unsettled')"); err != nil {
		t.Fatal(err)
	}
	return db
}
