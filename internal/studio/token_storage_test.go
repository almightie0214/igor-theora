package studio

import (
	"context"
	"database/sql"
	"path/filepath"
	"reflect"
	"testing"
)

var tokenStorageTables = []string{
	"studio_token_checks", "studio_token_assessments", "studio_token_requests",
	"studio_token_results", "studio_token_continuations",
}

func TestTokenStorageInitializesMissingTablesPreservesRun(t *testing.T) {
	ctx := context.Background()
	s, c, _ := loopFixture(t)
	if _, fresh, err := s.beginLoop(ctx, c); err != nil || !fresh {
		t.Fatal("begin loop", fresh, err)
	}
	before := tokenStorageRunEvidence(t, s.db, c.Run)
	for _, table := range tokenStorageTables {
		if _, err := s.db.Exec("DROP TABLE " + table); err != nil {
			t.Fatal(err)
		}
	}
	s.Shutdown()
	reopened, err := OpenStore(ctx, s.db)
	if err != nil {
		t.Fatal("existing database cannot initialize empty token storage", err)
	}
	for _, table := range tokenStorageTables {
		var count int
		if err := s.db.QueryRow("SELECT count(*) FROM " + table).Scan(&count); err != nil || count != 0 {
			t.Fatal("new token storage must be empty", table, count, err)
		}
	}
	if _, _, _, err := reopened.selectionMaterial(ctx, SelectionCommand{Lane: c.Lane, Run: c.Run, Invocation: "worker"}); err != nil {
		t.Fatal("ordinary worker selection requires no supervisor history", err)
	}
	if _, found, err := reopened.tokenContinuation(ctx, c.Run, "worker"); err != nil || found {
		t.Fatal("empty storage fabricated a continuation", found, err)
	}
	if after := tokenStorageRunEvidence(t, s.db, c.Run); !reflect.DeepEqual(before, after) {
		t.Fatal("startup changed the admitted run, budget or interrupted loop")
	}
	if _, _, err := reopened.beginLoop(ctx, c); err == nil {
		t.Fatal("startup removed the interrupted run fence")
	}
}

func tokenStorageRunEvidence(t *testing.T, db *sql.DB, run AgentRunID) [6]sql.NullString {
	t.Helper()
	var out [6]sql.NullString
	err := db.QueryRow(`SELECT r.admission,b.summary,l.result,l.state,l.cursor,l.owner FROM studio_runs r JOIN studio_budget_accounts b ON b.head=r.run_id JOIN studio_loops l ON l.run_id=r.run_id WHERE r.run_id=?`, run).Scan(&out[0], &out[1], &out[2], &out[3], &out[4], &out[5])
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestTokenStorageReopenPreservesRecordsAndImmutability(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tokens.sqlite")
	db, s := openJournal(t, path)
	_, err := db.Exec(`INSERT INTO studio_token_checks VALUES('event','run','check',1);
INSERT INTO studio_token_assessments VALUES('event','account','run','invocation','request','crew');
INSERT INTO studio_token_requests VALUES('invocation','wire');
INSERT INTO studio_token_results VALUES('event','result');
INSERT INTO studio_token_continuations VALUES('run','worker','event','receipt');`)
	if err != nil {
		t.Fatal(err)
	}
	s.Shutdown()
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, s = openJournal(t, path)
	if _, err := OpenStore(context.Background(), db); err != nil {
		t.Fatal("repeated open", err)
	}
	for i, table := range tokenStorageTables {
		column := []string{"request", "request", "request", "assessment", "receipt"}[i]
		want := []string{"check", "request", "wire", "result", "receipt"}[i]
		var got string
		if err := db.QueryRow("SELECT " + column + " FROM " + table).Scan(&got); err != nil || got != want {
			t.Fatal("existing evidence changed", table, got, err)
		}
		for _, statement := range []string{"UPDATE " + table + " SET " + column + "='changed'", "DELETE FROM " + table} {
			if _, err := db.Exec(statement); err == nil {
				t.Fatal("immutable evidence mutation accepted", statement)
			}
		}
	}
}

func TestTokenStorageMalformedTableRollsBackInitialization(t *testing.T) {
	db, s := openJournal(t, filepath.Join(t.TempDir(), "malformed.sqlite"))
	seedMismatchedJournal(t, db)
	_, err := db.Exec(`DROP TABLE studio_token_checks; DROP TABLE studio_token_results;
CREATE TABLE studio_token_checks(event TEXT PRIMARY KEY, evidence TEXT);
INSERT INTO studio_token_checks VALUES('event','keep');`)
	if err != nil {
		t.Fatal(err)
	}
	s.Shutdown()
	if _, err := OpenStore(context.Background(), db); err == nil {
		t.Fatal("malformed existing table accepted")
	}
	var count int
	if err := db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name='studio_token_results'`).Scan(&count); err != nil || count != 0 {
		t.Fatal("failed open committed partial initialization", count, err)
	}
	var evidence, body string
	if err := db.QueryRow(`SELECT evidence FROM studio_token_checks WHERE event='event'`).Scan(&evidence); err != nil || evidence != "keep" {
		t.Fatal("malformed table contents were rewritten", evidence, err)
	}
	if err := db.QueryRow(`SELECT body FROM studio_journal WHERE command='pending'`).Scan(&body); err != nil || body != "unresolved evidence" {
		t.Fatal("unrelated journal evidence changed", body, err)
	}
}

func TestTokenStorageMissingAssessmentCrewRollsBackInitialization(t *testing.T) {
	ctx := context.Background()
	s, c, _ := loopFixture(t)
	if _, fresh, err := s.beginLoop(ctx, c); err != nil || !fresh {
		t.Fatal("begin loop", fresh, err)
	}
	before := tokenStorageRunEvidence(t, s.db, c.Run)
	_, err := s.db.Exec(`DROP TABLE studio_token_assessments; DROP TABLE studio_token_results;
CREATE TABLE studio_token_assessments(event TEXT PRIMARY KEY, account TEXT NOT NULL,
run_id TEXT NOT NULL, invocation TEXT UNIQUE NOT NULL, request BLOB NOT NULL);
INSERT INTO studio_token_assessments VALUES('event','account','run','invocation','keep');`)
	if err != nil {
		t.Fatal(err)
	}
	s.Shutdown()
	if _, err := OpenStore(ctx, s.db); err == nil {
		t.Fatal("missing crew column accepted before ordinary worker selection")
	}
	var count int
	if err := s.db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name='studio_token_results'`).Scan(&count); err != nil || count != 0 {
		t.Fatal("failed open committed partial initialization", count, err)
	}
	var request string
	if err := s.db.QueryRow(`SELECT request FROM studio_token_assessments WHERE event='event'`).Scan(&request); err != nil || request != "keep" {
		t.Fatal("existing assessment evidence changed", request, err)
	}
	if after := tokenStorageRunEvidence(t, s.db, c.Run); !reflect.DeepEqual(before, after) {
		t.Fatal("failed initialization changed admitted run, budget or interrupted loop")
	}
}
