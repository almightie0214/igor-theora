package flow

import (
	"database/sql"
	"testing"
)

func TestExecutionOperationHistoryDoesNotAuthorizeDispatch(t *testing.T) {
	r, _, c := operationFixture(t)
	q := claimOperation(t, r, c)
	reserveOperation(t, r, q, "process-original", "repo")
	for _, state := range []string{"active", "settled"} {
		id := "historical-" + state
		if err := insertOperationForSchema(t, r, q, id, state); err != nil {
			t.Fatal(err)
		}
		if err := r.ValidateExecutionOperation(t.Context(), q, id, "repo"); err == nil {
			t.Fatal("history row authorized native dispatch", state)
		}
	}
	if ok, err := r.ReserveExecutionOperation(t.Context(), q, "next-live", "repo"); ok || err != nil {
		t.Fatal("live writer not serialized", ok, err)
	}
	if err := r.ReleaseExecutionOperationResources(t.Context(), releaseOperationCommand(q, "process-original", "repo")); err != nil {
		t.Fatal(err)
	}
	reserveOperation(t, r, q, "next-live", "repo")
	if err := r.ValidateExecutionOperation(t.Context(), q, "next-live", "repo"); err != nil {
		t.Fatal(err)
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
		held, err := loadExecutionResources(t.Context(), tx, &r.store.runtime)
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

// The fake executor has joined; the public release still rejects live children.
func deleteOperationSlotProbe(t *testing.T, r Root, q ExecutionRequest) error {
	t.Helper()
	return r.ReleaseExecutionResources(t.Context(), ExecutionClaim{Project: q.Project, RunID: q.RunID})
}
