package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"testing"
)

func TestCredentialSchemaRejectsOldLayoutWithoutMutation(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`CREATE TABLE studio_schema(singleton INTEGER PRIMARY KEY, version INTEGER NOT NULL);
INSERT INTO studio_schema VALUES(1,2);
CREATE TABLE studio_credentials(revision TEXT PRIMARY KEY, account TEXT NOT NULL, protected BLOB NOT NULL);
INSERT INTO studio_credentials VALUES('old','account',X'01020304');
CREATE TRIGGER studio_credentials_no_update BEFORE UPDATE ON studio_credentials BEGIN SELECT RAISE(ABORT,'immutable'); END;
CREATE TRIGGER studio_credentials_no_delete BEFORE DELETE ON studio_credentials BEGIN SELECT RAISE(ABORT,'immutable'); END;
CREATE TABLE studio_http_intents(dispatch TEXT PRIMARY KEY, evidence BLOB NOT NULL);
INSERT INTO studio_http_intents VALUES('unsettled',X'05060708');`)
	if err != nil {
		t.Fatal(err)
	}
	before := credentialSchemaSnapshot(t, db)
	if store, err := OpenStore(context.Background(), db); err == nil {
		store.Shutdown()
		t.Error("old credential layout admitted")
	}
	if after := credentialSchemaSnapshot(t, db); after != before {
		t.Fatal("opening converted historical schema or data")
	}
}

func credentialSchemaSnapshot(t *testing.T, db *sql.DB) string {
	t.Helper()
	rows, err := db.Query(`SELECT type,name,tbl_name,sql FROM sqlite_master ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	var objects [][4]sql.NullString
	for rows.Next() {
		var row [4]sql.NullString
		if err := rows.Scan(&row[0], &row[1], &row[2], &row[3]); err != nil {
			t.Fatal(err)
		}
		objects = append(objects, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	var cipher, intent []byte
	if err := db.QueryRow(`SELECT protected FROM studio_credentials WHERE revision='old'`).Scan(&cipher); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT evidence FROM studio_http_intents WHERE dispatch='unsettled'`).Scan(&intent); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(struct {
		Objects        [][4]sql.NullString
		Cipher, Intent []byte
	}{objects, cipher, intent})
	return string(raw)
}

func TestCredentialSchemaHasNoImplicitMetadata(t *testing.T) {
	db, s := openJournal(t, filepath.Join(t.TempDir(), "fresh.sqlite"))
	var count int
	if err := db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name IN ('studio_credentials_metadata','studio_credentials_no_delete')`).Scan(&count); err != nil || count != 0 {
		t.Fatal("obsolete credential trigger installed", count, err)
	}
	if _, err := db.Exec(`INSERT INTO studio_credentials VALUES('unbound','account',X'01')`); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM studio_credential_metadata`).Scan(&count); err != nil || count != 0 {
		t.Fatal("implicit metadata supplied", count, err)
	}
	s.Shutdown()
	if _, err := OpenStore(context.Background(), db); err == nil {
		t.Fatal("unbound ciphertext admitted on reopen")
	}
}

func TestCredentialSchemaRejectsUnmarkedNamespace(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	// SQLite identifiers are case insensitive; an existing namespace is not fresh.
	_, err = db.Exec(`CREATE TABLE STUDIO_CREDENTIALS(revision TEXT PRIMARY KEY, account TEXT NOT NULL, protected BLOB NOT NULL);
INSERT INTO STUDIO_CREDENTIALS VALUES('old','account',X'01020304');
CREATE TABLE STUDIO_HTTP_INTENTS(dispatch TEXT PRIMARY KEY, evidence BLOB NOT NULL);
INSERT INTO STUDIO_HTTP_INTENTS VALUES('unsettled',X'05060708');`)
	if err != nil {
		t.Fatal(err)
	}
	before := credentialSchemaSnapshot(t, db)
	if _, err := OpenStore(context.Background(), db); err == nil {
		t.Fatal("partial namespace initialized")
	}
	if after := credentialSchemaSnapshot(t, db); after != before {
		t.Fatal("partial namespace changed")
	}
}

func TestCredentialSchemaRejectsInstalledCompatibilityTriggers(t *testing.T) {
	for _, trigger := range []struct{ name, sql string }{
		{"studio_credentials_metadata", `CREATE TRIGGER studio_credentials_metadata AFTER INSERT ON studio_credentials BEGIN INSERT OR IGNORE INTO studio_credential_metadata VALUES(NEW.revision,NEW.account,'legacy','',0); END;`},
		{"studio_credentials_no_delete", `CREATE TRIGGER studio_credentials_no_delete BEFORE DELETE ON studio_credentials BEGIN SELECT RAISE(ABORT,'old protection'); END;`},
	} {
		t.Run(trigger.name, func(t *testing.T) {
			db, s := openJournal(t, filepath.Join(t.TempDir(), "installed.sqlite"))
			if _, err := db.Exec(trigger.sql); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(`INSERT INTO studio_refresh_claims VALUES('unsettled','account',1,'principal','command','refresh_unknown','')`); err != nil {
				t.Fatal(err)
			}
			var before, after, state string
			if err := db.QueryRow(`SELECT sql FROM sqlite_master WHERE name=?`, trigger.name).Scan(&before); err != nil {
				t.Fatal(err)
			}
			s.Shutdown()
			if _, err := OpenStore(context.Background(), db); err == nil {
				t.Fatal("installed compatibility trigger admitted")
			}
			if err := db.QueryRow(`SELECT sql FROM sqlite_master WHERE name=?`, trigger.name).Scan(&after); err != nil || after != before {
				t.Fatal("old trigger changed", err)
			}
			if err := db.QueryRow(`SELECT state FROM studio_refresh_claims WHERE credential='unsettled'`).Scan(&state); err != nil || state != "refresh_unknown" {
				t.Fatal("unknown state changed", err)
			}
		})
	}
}
