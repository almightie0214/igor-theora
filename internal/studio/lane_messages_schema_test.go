package studio

import (
	"context"
	"database/sql"
	"testing"
)

func TestLaneMessageSchemaMismatchDoesNotMigrate(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`CREATE TABLE studio_schema(singleton INTEGER PRIMARY KEY,version INTEGER NOT NULL); INSERT INTO studio_schema VALUES(1,2);` + schemaSQL + manifestSchemaSQL + accountsSchemaSQL)
	if err != nil {
		t.Fatal(err)
	}
	seedMismatchedJournal(t, db)
	if _, err = OpenStore(ctx, db); err == nil {
		t.Fatal("incomplete current schema accepted or migrated")
	}
	var version, tables int
	if err = db.QueryRow(`SELECT version FROM studio_schema`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name IN ('studio_lane_messages','studio_message_boundaries')`).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if version != 2 || tables != 0 {
		t.Fatal("mismatched storage mutated", version, tables)
	}
	var body string
	if err = db.QueryRow(`SELECT body FROM studio_journal WHERE command='pending'`).Scan(&body); err != nil || body != "unresolved evidence" {
		t.Fatal("journal not preserved", body, err)
	}
}

func seedMismatchedJournal(t *testing.T, db *sql.DB) {
	t.Helper()
	_, err := db.Exec(`INSERT INTO studio_rooms VALUES('room','project','room-command');
 INSERT INTO studio_lanes VALUES('lane','room','agent','role','lane-command');
 INSERT INTO studio_journal(lane,command,visibility,body) VALUES('lane','pending','private','unresolved evidence')`)
	if err != nil {
		t.Fatal(err)
	}
}
