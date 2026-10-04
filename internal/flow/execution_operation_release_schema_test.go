package flow

import (
	"context"
	"database/sql"
	"errors"
	"testing"
)

func TestExecutionOperationReleaseSchemaConflictFences(t *testing.T) {
	r, _, c := operationFixture(t)
	q := claimOperation(t, r, c)
	reserveOperation(t, r, q, "process-original", "repo")
	if err := insertOperationForSchema(t, r, q, "file-before", "active"); err == nil {
		t.Fatal("schema admitted conflicting local writer")
	}
	if err := r.ReleaseExecutionOperationResources(t.Context(), releaseOperationCommand(q, "process-original", "repo")); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"process-next", "gate"} {
		if err := insertOperationForSchema(t, r, q, id, "active"); err != nil {
			t.Fatal("schema retained released writer", id, err)
		}
		if err := r.SettleExecutionOperation(t.Context(), q, id, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := insertOperationForSchema(t, r, q, "file-after", "active"); err != nil {
		t.Fatal("schema retained released local writer", err)
	}
	if err := insertOperationForSchema(t, r, q, "file-conflict", "settled"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.store.db.Exec(`UPDATE flow_execution_operations SET state='active' WHERE operation_id='file-conflict'`); err == nil {
		t.Fatal("schema update escaped writer collision")
	}
	if err := r.SettleExecutionOperation(t.Context(), q, "file-after", true); err != nil {
		t.Fatal(err)
	}
	if _, err := r.store.db.Exec(`UPDATE flow_execution_operations SET state='active' WHERE operation_id='file-conflict'`); err != nil {
		t.Fatal("schema retained settled local collision", err)
	}
}

func insertOperationForSchema(t *testing.T, r Root, q ExecutionRequest, id, state string) error {
	t.Helper()
	_, err := r.store.db.Exec(`INSERT INTO flow_execution_operations VALUES(?,?,?,?,?,?)`, q.Project, q.RunID, id, "repo", canonicalJSON(q), state)
	return err
}

func TestExecutionOperationReleaseSchemaKeepsImmutableEvidence(t *testing.T) {
	r, _, c := operationFixture(t)
	q := claimOperation(t, r, c)
	reserveOperation(t, r, q, "file-original", "repo")
	command := releaseOperationCommand(q, "file-original", "repo")
	if _, err := r.store.db.Exec(`INSERT INTO flow_execution_operation_releases VALUES(?,?,?,?,?,?)`, q.Project, q.RunID, command.OperationID, "wrong-key", canonicalJSON(q), command.Receipt[:]); err == nil {
		t.Fatal("schema accepted mismatched original cleanup")
	}
	if err := r.ReleaseExecutionOperationResources(t.Context(), command); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{`UPDATE flow_execution_operation_releases SET effect_key='wrong-key'`, `DELETE FROM flow_execution_operation_releases`} {
		if _, err := r.store.db.Exec(query); err == nil {
			t.Fatal("schema allowed cleanup evidence rewrite", query)
		}
	}
}

func TestExecutionOperationReleaseResourceProjectionAndSlotFence(t *testing.T) {
	r, _, c := operationFixture(t)
	q := claimOperation(t, r, c)
	reserveOperation(t, r, q, "process-original", "repo")
	if err := deleteOperationSlotProbe(t, r, q); err == nil {
		t.Fatal("live writer did not retain slot")
	}
	if err := r.ReleaseExecutionOperationResources(t.Context(), releaseOperationCommand(q, "process-original", "repo")); err != nil {
		t.Fatal(err)
	}
	if err := deleteOperationSlotProbe(t, r, q); err != nil {
		t.Fatal("released writer retained local slot", err)
	}
	if err := r.store.write(t.Context(), func(tx *sql.Tx) error {
		held, err := loadExecutionResources(t.Context(), tx)
		if err != nil {
			return err
		}
		for _, scope := range held {
			if len(scope.EffectKeys) != 0 {
				t.Errorf("released writer remained a local resource: %+v", scope)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// Roll back even a successful deletion so this probe cannot change claim state.
func deleteOperationSlotProbe(t *testing.T, r Root, q ExecutionRequest) error {
	t.Helper()
	rollback := errors.New("rollback slot probe")
	err := r.store.write(t.Context(), func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(context.Background(), `DELETE FROM flow_claims WHERE project=? AND run_id=?`, q.Project, q.RunID); err != nil {
			return err
		}
		return rollback
	})
	if errors.Is(err, rollback) {
		return nil
	}
	return err
}
