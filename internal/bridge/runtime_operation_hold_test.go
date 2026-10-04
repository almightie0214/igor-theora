package bridge

import (
	"database/sql"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestRuntimeRefreshesExistingOperationHoldsBeforeInspection(t *testing.T) {
	dir := t.TempDir()
	config := resolvedTestConfig(t, dir)
	runtime, err := openRuntime(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	if err := runtime.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := openDatabase(t.Context(), filepath.Join(dir, "bridge.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	previous, err := os.ReadFile(filepath.Join("..", "flow", "testdata", "previous_operation_holds.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(string(previous)); err != nil {
		t.Fatal(err)
	}
	assertRuntimeHoldRefreshRollback(t, db)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		runtime, err := openRuntime(t.Context(), config)
		if err != nil {
			t.Fatal("existing DB cannot reach current Flow owner", err)
		}
		for _, definition := range runtimeOperationHolds(t, runtime.database) {
			if strings.Contains(definition, "LIKE 'process-%'") {
				t.Error("old generic fence survived startup")
			}
		}
		if err := runtime.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func assertRuntimeHoldRefreshRollback(t *testing.T, db *sql.DB) {
	t.Helper()
	before := runtimeOperationHolds(t, db)
	// Fail the paired owner inspection after Flow's definition replacement. The
	// surrounding startup transaction must restore both original definitions.
	if _, err := db.Exec(`DROP TRIGGER studio_accounts_no_update`); err != nil {
		t.Fatal(err)
	}
	if err := prepareOwnerStorage(t.Context(), db); err == nil {
		t.Fatal("invalid Studio schema accepted")
	}
	if got := runtimeOperationHolds(t, db); !reflect.DeepEqual(before, got) {
		t.Fatal("paired startup failure committed trigger refresh")
	}
	if _, err := db.Exec(`CREATE TRIGGER studio_accounts_no_update BEFORE UPDATE ON studio_accounts BEGIN SELECT RAISE(ABORT,'immutable account history'); END`); err != nil {
		t.Fatal(err)
	}
}

func runtimeOperationHolds(t *testing.T, db *sql.DB) []string {
	t.Helper()
	var definitions []string
	for _, name := range []string{"flow_execution_operation_insert_hold", "flow_execution_operation_update_hold"} {
		var definition string
		if err := db.QueryRow(`SELECT sql FROM sqlite_master WHERE type='trigger' AND name=?`, name).Scan(&definition); err != nil {
			t.Fatal(err)
		}
		definitions = append(definitions, definition)
	}
	return definitions
}
