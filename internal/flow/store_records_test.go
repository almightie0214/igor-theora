package flow

import (
	"context"
	"database/sql"
	"testing"
)

// Persistence fixtures exercise the storage boundary, not future publish or
// settlement commands. Graph validation remains the command owner's concern.
const recordFixture = `
INSERT INTO flow_goals VALUES('p','g','goal','objective','active','tg',1);
INSERT INTO flow_tasks VALUES('p','t','g','task','objective',0,'active','eg',1);
INSERT INTO flow_graphs VALUES('p','tg',1,'task','g',NULL,1,zeroblob(32),x'01');
INSERT INTO flow_graphs VALUES('p','eg',1,'execution','g','t',1,zeroblob(32),x'02');
INSERT INTO flow_nodes(project,graph_id,graph_revision,id,node_key,task_id,state,reason) VALUES('p','eg',1,'n','node','t','running',x'01');
INSERT INTO flow_epochs(epoch,started_utc) VALUES(1,'2026-01-01T00:00:00Z');
INSERT INTO flow_runs(project,id,graph_id,graph_revision,node_id,task_graph_id,task_graph_revision,ordinal,epoch,claim_token,state,fixed_inputs,fixed_policy,replay_class)
 VALUES('p','r','eg',1,'n','tg',1,1,1,'token','running',x'01',x'02','side_effect_free');
INSERT INTO flow_slots VALUES(1,'p','r',1,'token','active',30000000000,'2026-01-01T00:00:00Z');
INSERT INTO flow_artifacts VALUES('p','a','text',1,zeroblob(32),x'0102','r','out');
INSERT INTO flow_events(project,schema_version,entity_id,command_id,run_id,evidence) VALUES('p',1,'n','c','r',x'01');
INSERT INTO flow_receipts VALUES('p','c',zeroblob(32),x'01');
`

func TestStoreRecordsSurviveReopen(t *testing.T) {
	ctx := context.Background()
	path := storePath(t)
	db := fileDatabase(t, path)
	s, err := newStore(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.write(ctx, func(tx *sql.Tx) error { _, err := tx.Exec(recordFixture); return err }); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db = fileDatabase(t, path)
	s, err = newStore(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := s.connection(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	for _, table := range []string{"flow_goals", "flow_tasks", "flow_nodes", "flow_runs", "flow_epochs", "flow_slots", "flow_artifacts", "flow_events", "flow_receipts"} {
		var count int
		if err := conn.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&count); err != nil || count != 1 {
			t.Fatalf("%s: %d %v", table, count, err)
		}
	}
	var payload []byte
	if err := conn.QueryRowContext(ctx, "SELECT payload FROM flow_artifacts").Scan(&payload); err != nil || string(payload) != "\x01\x02" {
		t.Fatalf("artifact: %x %v", payload, err)
	}
	for _, statement := range []string{
		"UPDATE flow_graphs SET definition=x'03'",
		"DELETE FROM flow_graphs",
		"UPDATE flow_artifacts SET payload=x'03'",
		"DELETE FROM flow_artifacts",
		"UPDATE flow_events SET evidence=x'03'",
		"DELETE FROM flow_events",
		"UPDATE flow_receipts SET result_identity=x'03'",
		"DELETE FROM flow_receipts",
		"INSERT INTO flow_artifacts VALUES('p','big','text',1,zeroblob(32),zeroblob(1048577),'r','big')",
		"INSERT INTO flow_artifact_sources VALUES('other','a','a')",
		"INSERT INTO flow_runs(project,id,graph_id,graph_revision,node_id,task_graph_id,task_graph_revision,ordinal,epoch,claim_token,state,fixed_inputs,fixed_policy,replay_class) VALUES('p','r2','eg',1,'n','tg',1,2,1,'token2','running',x'01',x'02','side_effect_free')",
	} {
		if _, err := conn.ExecContext(ctx, statement); err == nil {
			t.Fatalf("constraint accepted: %s", statement)
		}
	}
}

func TestStoreFailedMigrationIsAtomic(t *testing.T) {
	ctx := context.Background()
	db := fileDatabase(t, storePath(t))
	// A name collision forces failure after the first schema statement.
	if _, err := db.Exec("CREATE TABLE flow_tasks(sentinel TEXT)"); err != nil {
		t.Fatal(err)
	}
	if _, err := newStore(ctx, db); err == nil {
		t.Fatal("migration unexpectedly succeeded")
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE name IN ('flow_schema','flow_goals')").Scan(&count); err != nil || count != 0 {
		t.Fatalf("partial migration: %d %v", count, err)
	}
}

func TestStoreCommitFailureRollsBack(t *testing.T) {
	ctx := context.Background()
	db := fileDatabase(t, storePath(t))
	s, err := newStore(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	// Deferred FK failure occurs at Commit, not while the callback is running.
	err = s.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO flow_goals VALUES('p','g','goal','o','active','missing',1)")
		if err != nil {
			t.Fatalf("expected deferred check: %v", err)
		}
		return nil
	})
	if err == nil {
		t.Fatal("commit failure reported as success")
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM flow_goals").Scan(&count); err != nil || count != 0 {
		t.Fatalf("commit rollback: %d %v", count, err)
	}
}
