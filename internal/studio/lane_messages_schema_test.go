package studio

import (
	"context"
	"database/sql"
	"reflect"
	"testing"
)

func TestLaneMessageStorageInitializesMissingObjectsPreservesRun(t *testing.T) {
	for _, missing := range []string{
		`DROP TABLE studio_lane_messages; DROP TABLE studio_message_boundaries`,
		`DROP TABLE studio_lane_messages`,
		`DROP TABLE studio_message_boundaries`,
		`DROP TRIGGER studio_lane_messages_transition; DROP TRIGGER studio_message_boundaries_no_delete`,
	} {
		t.Run(missing, func(t *testing.T) {
			ctx := context.Background()
			s, c, _ := loopFixture(t)
			if _, fresh, err := s.beginLoop(ctx, c); err != nil || !fresh {
				t.Fatal("begin loop", fresh, err)
			}
			if _, err := s.Append(ctx, AppendCommand{Lane: c.Lane, Command: "pending", Visibility: Private, Body: "unresolved evidence"}); err != nil {
				t.Fatal(err)
			}
			if _, err := s.db.Exec(`INSERT INTO studio_http_intents VALUES('pending',(SELECT json_object('Kind','studio','Project',project,'Studio',json_object('AgentRun',run_id,'Execution',json_extract(admission,'$.Origin.WorkExecution.RunID'),'Epoch',json_extract(admission,'$.Origin.WorkExecution.Epoch'),'ClaimToken',json_extract(admission,'$.Origin.WorkExecution.ClaimToken'))) FROM studio_runs WHERE run_id=?),'selection','unsettled request')`, c.Run); err != nil {
				t.Fatal(err)
			}
			before := tokenStorageRunEvidence(t, s.db, c.Run)
			if _, err := s.db.Exec(missing); err != nil {
				t.Fatal(err)
			}
			s.Shutdown()
			reopened, err := OpenStore(ctx, s.db)
			if err != nil {
				t.Fatal("missing independent storage prevents startup", err)
			}
			for _, table := range []string{"studio_lane_messages", "studio_message_boundaries"} {
				var count int
				if err := s.db.QueryRow("SELECT count(*) FROM " + table).Scan(&count); err != nil || count != 0 {
					t.Fatal("new storage must be empty", table, count, err)
				}
			}
			assertLaneStartupEvidence(t, s.db, c.Run, before)
			if _, _, err := reopened.beginLoop(ctx, c); err == nil {
				t.Fatal("startup removed interrupted run fence")
			}
			_, err = reopened.SubmitLaneMessage(ctx, LaneMessageCommand{Lane: c.Lane, Run: c.Run, Command: "note", Kind: "note", Body: "new message"})
			if err != nil {
				t.Fatal("initialized inbox unusable", err)
			}
			if _, err := OpenStore(ctx, s.db); err != nil {
				t.Fatal("repeated initialization", err)
			}
		})
	}
}

func assertLaneStartupEvidence(t *testing.T, db *sql.DB, run AgentRunID, before [6]sql.NullString) {
	t.Helper()
	if after := tokenStorageRunEvidence(t, db, run); !reflect.DeepEqual(before, after) {
		t.Fatal("startup changed run, budget or interrupted loop")
	}
	var body, request string
	if err := db.QueryRow(`SELECT body FROM studio_journal WHERE command='pending'`).Scan(&body); err != nil || body != "unresolved evidence" {
		t.Fatal("journal changed", body, err)
	}
	if err := db.QueryRow(`SELECT evidence FROM studio_http_intents WHERE dispatch='pending'`).Scan(&request); err != nil || request != "unsettled request" {
		t.Fatal("unsettled request changed", request, err)
	}
	var count int
	if err := db.QueryRow(`SELECT count(*) FROM studio_http_responses WHERE dispatch='pending'`).Scan(&count); err != nil || count != 0 {
		t.Fatal("startup fabricated a response", count, err)
	}
}

func TestLaneMessageStorageReopenPreservesReceiptsAndTriggers(t *testing.T) {
	ctx := context.Background()
	s, c := messageFixture(t)
	first, err := s.SubmitLaneMessage(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.db.Exec(`INSERT INTO studio_loops(run_id,request) VALUES(?, '{}')`, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	batch, err := s.bindLaneMessages(ctx, c.Lane, c.Run, "invocation")
	if err != nil || len(batch) != 1 {
		t.Fatal(batch, err)
	}
	if _, err := s.db.Exec(`DROP TRIGGER studio_lane_messages_no_delete; DROP TRIGGER studio_message_boundaries_no_update`); err != nil {
		t.Fatal(err)
	}
	s.Shutdown()
	reopened, err := OpenStore(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	again, err := reopened.bindLaneMessages(ctx, c.Lane, c.Run, "invocation")
	if err != nil || !reflect.DeepEqual(batch, again) || again[0].Sequence != first.Sequence {
		t.Fatal("receipt or boundary changed", again, err)
	}
	for _, statement := range []string{
		`DELETE FROM studio_lane_messages`,
		`UPDATE studio_lane_messages SET state='rejected'`,
		`DELETE FROM studio_message_boundaries`,
		`UPDATE studio_message_boundaries SET invocation='changed'`,
	} {
		if _, err := s.db.Exec(statement); err == nil {
			t.Fatal("immutable receipt mutation accepted", statement)
		}
	}
}

func TestLaneMessageMalformedStorageRollsBackInitialization(t *testing.T) {
	s, _ := messageFixture(t)
	_, err := s.db.Exec(`DROP TABLE studio_lane_messages; DROP TABLE studio_message_boundaries;
CREATE TABLE studio_lane_messages(sequence INTEGER PRIMARY KEY, evidence TEXT);
INSERT INTO studio_lane_messages VALUES(1,'preserve malformed evidence')`)
	if err != nil {
		t.Fatal(err)
	}
	s.Shutdown()
	if _, err := OpenStore(context.Background(), s.db); err == nil {
		t.Fatal("malformed table accepted or converted")
	}
	var evidence string
	if err := s.db.QueryRow(`SELECT evidence FROM studio_lane_messages WHERE sequence=1`).Scan(&evidence); err != nil || evidence != "preserve malformed evidence" {
		t.Fatal("existing row changed", evidence, err)
	}
	var count int
	if err := s.db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name='studio_message_boundaries' OR type='trigger' AND tbl_name='studio_lane_messages'`).Scan(&count); err != nil || count != 0 {
		t.Fatal("failed initialization committed new objects", count, err)
	}
}

func TestLaneMessageSchemaMismatchDoesNotMigrate(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	_, err = db.Exec(schemaSQL + manifestSchemaSQL + accountsSchemaSQL)
	if err != nil {
		t.Fatal(err)
	}
	seedMismatchedJournal(t, db)
	if _, err = OpenStore(ctx, db); err == nil {
		t.Fatal("incomplete current schema accepted or migrated")
	}
	var tables int
	if err = db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name IN ('studio_lane_messages','studio_message_boundaries')`).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if tables != 0 {
		t.Fatal("mismatched storage mutated", tables)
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
