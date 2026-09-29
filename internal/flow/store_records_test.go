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
INSERT INTO flow_tasks VALUES('p','t','g','task','objective',0,'active','eg');
INSERT INTO flow_graphs VALUES('p','tg',1,'task','g',NULL,zeroblob(32),x'01');
INSERT INTO flow_workflows VALUES('p','eg','g','t','','','initial',x'01');
INSERT INTO flow_current_workflows VALUES('p','t','eg');
INSERT INTO flow_work_units VALUES('p','eg','n','','meaning','implementation','{"ID":"n","Key":"node"}',x'01');
INSERT INTO flow_work_progress(project,workflow_id,id,state,reason) VALUES('p','eg','n','running',x'01');
INSERT INTO flow_epochs(epoch,started_utc) VALUES(1,'2026-01-01T00:00:00Z');
INSERT INTO flow_executions(project,id,workflow_id,work_unit,task_graph_id,task_graph_revision,epoch,claim_token,fixed_inputs,fixed_policy,replay_class,origin) VALUES('p','r','eg','n','tg',1,1,'token',x'01',x'02','side_effect_free',x'01');
INSERT INTO flow_claims VALUES('p','r',1,'token','active',30000000000,'2026-01-01T00:00:00Z');
UPDATE flow_work_progress SET current_execution='r' WHERE project='p' AND workflow_id='eg' AND id='n';
INSERT INTO flow_artifacts VALUES('p','a','text',zeroblob(32),x'0102','r','out');
INSERT INTO flow_events(project,entity_id,command_id,run_id,evidence) VALUES('p','n','c','r',x'01');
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
	for _, table := range []string{"flow_goals", "flow_tasks", "flow_work_units", "flow_work_progress", "flow_executions", "flow_epochs", "flow_claims", "flow_artifacts", "flow_events", "flow_receipts"} {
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
		"INSERT INTO flow_artifacts VALUES('p','big','text',zeroblob(32),zeroblob(1048577),'r','big')",
		"INSERT INTO flow_artifact_sources VALUES('other','a','a')",
		"INSERT INTO flow_executions(project,id,workflow_id,work_unit,task_graph_id,task_graph_revision,epoch,claim_token,fixed_inputs,fixed_policy,replay_class,origin) VALUES('p','r2','foreign','n','tg',1,1,'token2',x'01',x'02','side_effect_free',x'01')",
		"UPDATE flow_executions SET fixed_policy=x'03'",
		"DELETE FROM flow_executions",
		"UPDATE flow_work_units SET definition=x'03'",
		"DELETE FROM flow_work_units",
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
	if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE name IN ('flow_goals','flow_graphs')").Scan(&count); err != nil || count != 0 {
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

// Fault injection only: normal writers cannot alter the accepted native evidence.
func allowNativeObservationCorruption(t *testing.T, r Root) {
	t.Helper()
	if _, err := r.store.db.Exec("DROP TRIGGER IF EXISTS flow_execution_observations_no_update"); err != nil {
		t.Fatal(err)
	}
}
