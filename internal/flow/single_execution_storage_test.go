package flow

import (
	"bytes"
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

//go:embed testdata/execution_authority_storage.sql
var executionAuthorityStorageFixture string

func executionTransitionFixture(t *testing.T) (*sql.DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "execution.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	ddl := executionAuthorityStorageFixture + integrationSchemaSQL + executionScopeSchemaSQL + executionControlSchemaSQL + tokenAllocationSchema + workAgentSchema + prerequisiteSchema + investigationSchema + knowledgeSchema + currentExecutionSchema + workflowSchema + preservedSourceSchema
	if _, err = db.Exec(ddl); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO flow_epochs(epoch,started_utc) VALUES(1,'original')"); err != nil {
		t.Fatal(err)
	}
	for _, project := range []string{"p", "q"} {
		if err = seedExecutionTransition(db, project); err != nil {
			t.Fatal(err)
		}
	}
	return db, path
}

func seedExecutionTransition(db *sql.DB, project string) error {
	statements := []string{
		`INSERT INTO flow_events(project,entity_id,run_id,evidence) VALUES(?,'original-event','same-id',x'00ff0d0a')`,
		`INSERT INTO flow_goals(project,id,goal_key,objective,state) VALUES(?,'g','key','objective','active')`,
		`INSERT INTO flow_tasks(project,id,goal_id,task_key,objective,state) VALUES(?,'t','g','task','objective','active')`,
		`INSERT INTO flow_graphs(project,id,revision,kind,goal_id,content_digest,definition) VALUES(?,'graph',1,'task','g',zeroblob(32),x'00ff')`,
		`INSERT INTO flow_workflows(project,id,goal_id,task_id,previous_checkpoint,reason,specification) VALUES(?,'w','g','t','','start',x'00ff')`,
		`INSERT INTO flow_work_units(project,workflow_id,id,parent_id,meaning,session_purpose,definition,requirements) VALUES(?,'w','u','','work','implement','{}',x'00ff')`,
		`INSERT INTO flow_executions(project,id,workflow_id,work_unit,task_graph_id,task_graph_revision,epoch,claim_token,fixed_inputs,fixed_policy,replay_class,origin) VALUES(?,'same-id','w','u','graph',1,1,? || '-token',x'00ff',x'fe00','local',x'ff000a')`,
		`INSERT INTO flow_claims(project,run_id,epoch,claim_token,state,lease_duration_ns,lease_observed_utc) VALUES(?,'same-id',1,'token','quarantined',1,'original')`,
		`INSERT INTO flow_execution_resources(project,run_id,resources) VALUES(?,'same-id',x'feff00')`,
		`INSERT INTO flow_execution_observations(project,run_id,result_id,epoch,claim_token,result_digest,result,receipt) VALUES(?,'same-id','result',1,'token',zeroblob(32),x'00ff0d0a',x'fe00ff')`,
		`INSERT INTO flow_execution_stopped_dispatches(project,run_id,epoch,claim_token) VALUES(?,'same-id',1,'a'),(?,'same-id',2,'b')`,
		`INSERT INTO flow_execution_operations(project,run_id,operation_id,effect_key,claim,state) VALUES(?,'same-id','process-original',? || '-effect',x'00fffe','unknown')`,
		`INSERT INTO flow_receipts(project,command_id,payload_digest,result_identity) VALUES(?,'original-stop',zeroblob(32),x'00ff0d0a')`,
	}
	statements = append(statements,
		`INSERT INTO flow_integration_queue(identity,integration_git_target_key,project,goal_id,task_id,workflow_id,prepare_work,branch_id,round,priority,ready_sequence,reserved) SELECT project||'-reservation',project||'-target',project,'g','t','w','u','branch',1,0,sequence,1 FROM flow_events WHERE project=?`,
		`INSERT INTO flow_integration_intents(identity,reservation,project,run_id,state,evidence) VALUES(?||'-intent',?||'-reservation',?,'same-id','unknown',x'feff000a')`,
		`INSERT INTO flow_token_allocations(project,workflow,account,policy,position,event,request,receipt,run_id) VALUES(?,'w','original-account','policy',1,'event',x'00ff',x'feff','same-id')`,
	)
	for _, statement := range statements {
		args := []any{project}
		for len(args) < bytes.Count([]byte(statement), []byte("?")) {
			args = append(args, project)
		}
		if _, err := db.Exec(statement, args...); err != nil {
			return err
		}
	}
	return nil
}

func transitionFixtureStorage(ctx context.Context, tx *sql.Tx) error {
	if err := TransitionExecutionStorage(ctx, tx); err != nil {
		return err
	}
	if err := InitializeFeatureStorage(ctx, tx); err != nil {
		return err
	}
	return currentSchema.Verify(ctx, tx)
}

func TestExecutionStorageTransitionPreservesHistoryAndReopens(t *testing.T) {
	db, path := executionTransitionFixture(t)
	ctx := context.Background()
	before := executionTransitionEvidence(t, db)
	for i := 0; i < 3; i++ {
		if err := WithStorageTransaction(ctx, db, func(tx *sql.Tx) error { return transitionFixtureStorage(ctx, tx) }); err != nil {
			t.Fatal(err)
		}
		if got := executionTransitionEvidence(t, db); !bytes.Equal(before, got) {
			t.Fatal("original evidence bytes changed")
		}
		assertExecutionTransitionShape(t, db)
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		var err error
		db, err = sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		db.SetMaxOpenConns(1)
		t.Cleanup(func() { db.Close() })
	}
}

func executionTransitionEvidence(t *testing.T, db *sql.DB) []byte {
	t.Helper()
	var evidence []byte
	queries := []string{
		`SELECT json_array(project,sequence,entity_id,run_id,hex(evidence)) FROM flow_events ORDER BY project,sequence`,
		`SELECT json_array(project,identity,reservation,run_id,state,hex(evidence)) FROM flow_integration_intents ORDER BY project,identity`,
		`SELECT json_array(project,identity,reserved,ready_sequence) FROM flow_integration_queue ORDER BY project,identity`,
		`SELECT json_array(project,workflow,account,policy,position,event,hex(request),hex(receipt),run_id) FROM flow_token_allocations ORDER BY project,workflow,position`,
		`SELECT json_array(project,id,sequence,hex(origin),hex(fixed_inputs),hex(fixed_policy)) FROM flow_executions ORDER BY project,id`,
		`SELECT json_array(project,run_id,result_id,hex(result_digest),hex(result),hex(receipt)) FROM flow_execution_observations ORDER BY project,run_id`,
		`SELECT json_array(project,run_id,hex(resources)) FROM flow_execution_resources ORDER BY project,run_id`,
		`SELECT json_array(project,run_id,operation_id,effect_key,state,hex(claim)) FROM flow_execution_operations ORDER BY project,run_id,operation_id`,
		`SELECT json_array(project,command_id,hex(payload_digest),hex(result_identity)) FROM flow_receipts ORDER BY project,command_id`,
	}
	for _, query := range queries {
		rows, err := db.Query(query)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var value string
			if err = rows.Scan(&value); err != nil {
				t.Fatal(err)
			}
			evidence = append(evidence, []byte(value)...)
			evidence = append(evidence, 10)
		}
		if err = errors.Join(rows.Err(), rows.Close()); err != nil {
			t.Fatal(err)
		}
	}
	return evidence
}

func assertExecutionTransitionShape(t *testing.T, db *sql.DB) {
	t.Helper()
	var count int
	if err := db.QueryRow(`SELECT count(*) FROM flow_executions WHERE id='same-id'`).Scan(&count); err != nil || count != 2 {
		t.Fatalf("historical project IDs: %d %v", count, err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM flow_execution_stopped_dispatches`).Scan(&count); err != nil || count != 2 {
		t.Fatalf("stop projection: %d %v", count, err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name IN ('flow_epochs','flow_claims')`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("old authority remains: %d %v", count, err)
	}
	if _, err := db.Exec(`INSERT INTO flow_executions(project,id,workflow_id,work_unit,task_graph_id,task_graph_revision,fixed_inputs,fixed_policy,replay_class,origin) SELECT 'third',id,workflow_id,work_unit,task_graph_id,task_graph_revision,fixed_inputs,fixed_policy,replay_class,origin FROM flow_executions WHERE project='p'`); err == nil || !strings.Contains(err.Error(), "execution identity already exists") {
		t.Fatalf("global ID trigger did not reject collision: %v", err)
	}
}

func TestExecutionStorageTransitionFailureRollsBackOwners(t *testing.T) {
	db, _ := executionTransitionFixture(t)
	before := executionTransitionEvidence(t, db)
	sentinel := errors.New("second owner initialization failed")
	err := WithStorageTransaction(context.Background(), db, func(tx *sql.Tx) error {
		if err := transitionFixtureStorage(context.Background(), tx); err != nil {
			return err
		}
		if _, err := tx.Exec(`CREATE TABLE studio_pair_probe(receipt BLOB); INSERT INTO studio_pair_probe VALUES(x'00ff')`); err != nil {
			return err
		}
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatal(err)
	}
	var count int
	if err = db.QueryRow(`SELECT count(*) FROM pragma_table_info('flow_executions') WHERE name='epoch'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("old schema not restored: %d %v", count, err)
	}
	if err = db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name='studio_pair_probe'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("paired owner not rolled back: %d %v", count, err)
	}
	if got := executionTransitionEvidence(t, db); !bytes.Equal(before, got) {
		t.Fatal("rollback changed history")
	}
	if err = WithStorageTransaction(context.Background(), db, func(tx *sql.Tx) error { return transitionFixtureStorage(context.Background(), tx) }); err != nil {
		t.Fatal(err)
	}
}

func TestExecutionStorageTransitionRejectsForeignKeyLoss(t *testing.T) {
	db, _ := executionTransitionFixture(t)
	err := WithStorageTransaction(context.Background(), db, func(tx *sql.Tx) error {
		if err := transitionFixtureStorage(context.Background(), tx); err != nil {
			return err
		}
		_, err := tx.Exec(`UPDATE flow_execution_resources SET project='missing' WHERE project='p'`)
		return err
	})
	if err == nil {
		t.Fatal("foreign key violation committed")
	}
	var count int
	if err = db.QueryRow(`SELECT count(*) FROM flow_execution_resources WHERE project='p'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("FK failure did not roll back: %d %v", count, err)
	}
}

func TestExecutionStorageTransitionDefinitionFailureRollsBack(t *testing.T) {
	db, _ := executionTransitionFixture(t)
	before := executionTransitionEvidence(t, db)
	err := WithStorageTransaction(context.Background(), db, func(tx *sql.Tx) error {
		// Force definition installation to fail after all four table copies. This
		// also proves a callback's own DDL is in the same rollback boundary.
		if _, err := tx.Exec(`CREATE TRIGGER flow_execution_global_identity BEFORE INSERT ON flow_goals BEGIN SELECT 1; END;`); err != nil {
			return err
		}
		return TransitionExecutionStorage(context.Background(), tx)
	})
	if err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected definition failure: %v", err)
	}
	var count int
	if err = db.QueryRow(`SELECT count(*) FROM pragma_table_info('flow_executions') WHERE name='epoch'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("copied tables not rolled back: %d %v", count, err)
	}
	if err = db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name='flow_execution_global_identity'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("callback DDL not rolled back: %d %v", count, err)
	}
	if got := executionTransitionEvidence(t, db); !bytes.Equal(before, got) {
		t.Fatal("definition rollback changed evidence")
	}
	if err = db.QueryRow(`PRAGMA foreign_keys`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("connection FK invariant not restored: %d %v", count, err)
	}
}

func TestExecutionStorageTransitionInitializesMissingFeatures(t *testing.T) {
	db, _ := executionTransitionFixture(t)
	if _, err := db.Exec(`DROP TABLE flow_execution_resources; DROP TABLE flow_execution_stopped_dispatches`); err != nil {
		t.Fatal(err)
	}
	if err := WithStorageTransaction(context.Background(), db, func(tx *sql.Tx) error {
		return transitionFixtureStorage(context.Background(), tx)
	}); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRow(`SELECT count(*) FROM flow_execution_resources`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("missing independent storage was not initialized: %d %v", count, err)
	}
}
