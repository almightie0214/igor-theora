package flow

import (
	"database/sql"
	_ "embed"
	"reflect"
	"strings"
	"testing"
)

// The previously deployed definitions are test input, never a runtime branch.
//
//go:embed testdata/previous_operation_holds.sql
var previousOperationHolds string

func TestOperationHoldOwnerReopenRefreshesAtomically(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "repeated-reopen", true: "rollback"}[fail], func(t *testing.T) {
			r, _, c := operationFixture(t)
			q := claimOperation(t, r, c)
			reserveOperation(t, r, q, "process-original", "repo")
			if err := r.ReleaseExecutionOperationResources(t.Context(), releaseOperationCommand(q, "process-original", "repo")); err != nil {
				t.Fatal(err)
			}
			if _, err := r.store.db.Exec(strings.ReplaceAll(previousOperationHolds, "DROP TRIGGER ", "DROP TRIGGER IF EXISTS ")); err != nil {
				t.Fatal(err)
			}
			before := operationHoldSnapshot(t, r.store.db)
			if err := insertOperationForSchema(t, r, q, "process-probe", "active"); err == nil {
				t.Fatal("fixture lacks previous fence")
			}
			original := executionResourceSchemaSQL
			if fail {
				executionResourceSchemaSQL += "\nSELECT missing_refresh_function();"
			}
			_, err := Open(t.Context(), r.store.db)
			executionResourceSchemaSQL = original
			if fail {
				if err == nil || !strings.Contains(err.Error(), "missing_refresh_function") {
					t.Fatal("fault did not reach owner refresh", err)
				}
				if got := operationHoldSnapshot(t, r.store.db); !reflect.DeepEqual(before, got) {
					t.Fatal("failed refresh changed definitions or rows", before, got)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if _, err := Open(t.Context(), r.store.db); err != nil {
					t.Fatal(err)
				}
				assertCurrentOperationHolds(t, r.store.db, before)
			}
			if err := insertOperationForSchema(t, r, q, "process-probe", "active"); err != nil {
				t.Fatal("refreshed insert retained old fence", err)
			}
		})
	}
}

func assertCurrentOperationHolds(t *testing.T, db *sql.DB, before []string) {
	t.Helper()
	got := operationHoldSnapshot(t, db)
	if !reflect.DeepEqual(before[2:], got[2:]) {
		t.Fatal("owner refresh rewrote operation/release/receipt rows")
	}
	if got[0] != "" || got[1] != "" {
		t.Fatal("previous predicate survived reopen")
	}
}

func operationHoldSnapshot(t *testing.T, db *sql.DB) []string {
	t.Helper()
	queries := []string{
		`SELECT coalesce((SELECT sql FROM sqlite_master WHERE name='flow_execution_operation_insert_hold'),'')`,
		`SELECT coalesce((SELECT sql FROM sqlite_master WHERE name='flow_execution_operation_update_hold'),'')`,
		`SELECT coalesce(group_concat(v),'') FROM (SELECT project||run_id||operation_id||effect_key||hex(claim)||state v FROM flow_execution_operations ORDER BY project,run_id,operation_id)`,
		`SELECT coalesce(group_concat(v),'') FROM (SELECT project||run_id||operation_id||effect_key||hex(claim)||hex(receipt_digest) v FROM flow_execution_operation_releases ORDER BY project,run_id,operation_id)`,
		`SELECT coalesce(group_concat(v),'') FROM (SELECT hex(command_id)||hex(payload_digest)||hex(result_identity) v FROM flow_receipts ORDER BY project,command_id)`,
	}
	values := make([]string, len(queries))
	for i, query := range queries {
		if err := db.QueryRow(query).Scan(&values[i]); err != nil {
			t.Fatal(err)
		}
	}
	return values
}
