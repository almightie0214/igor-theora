package flow

import (
	"testing"
)

func TestOpenInitializesIndependentWorkAgentTables(t *testing.T) {
	db := fileDatabase(t, storePath(t))
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	withoutWorkAgents := schemaSQL + executionResourceSchemaSQL + integrationSchemaSQL + executionScopeSchemaSQL + executionPolicySchemaSQL + executionControlSchemaSQL + scopedExecutionControlSchemaSQL + tokenAllocationSchema + prerequisiteSchema + investigationSchema + knowledgeSchema + currentExecutionSchema + workflowSchema
	if _, err = tx.ExecContext(t.Context(), withoutWorkAgents); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	tx, err = db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	state, err := InspectStorage(t.Context(), tx)
	if rollbackErr := tx.Rollback(); err != nil || rollbackErr != nil || state != StorageCurrent {
		t.Fatal("current core schema was rejected", state, err, rollbackErr)
	}
	root, err := Open(t.Context(), db)
	if err != nil {
		t.Fatal("independent current-contract tables were not initialized", err)
	}
	var tables int
	if err = root.store.db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name IN ('flow_work_agents','flow_run_agents')`).Scan(&tables); err != nil || tables != 2 {
		t.Fatal("work Agent tables missing", tables, err)
	}
}
