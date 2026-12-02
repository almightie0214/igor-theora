package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestPlanMigrations(t *testing.T) {
	steps := syntheticMigrations()
	for _, tc := range []struct {
		name         string
		from, target int
		steps        []migration
		count        int
		failure      bool
	}{
		{"chain", 4, 7, steps, 3, false},
		{"suffix", 5, 7, steps, 2, false},
		{"current", 7, 7, steps, 0, false},
		{"legacy", 3, 7, steps, 0, true},
		{"unversioned", 0, 5, steps, 0, true},
		{"downgrade", 7, 5, steps, 0, true},
		{"missing", 4, 8, steps, 0, true},
		{"gap", 4, 7, []migration{steps[0], steps[2]}, 0, true},
		{"duplicate", 4, 5, []migration{steps[0], steps[0]}, 0, true},
		{"cycle", 4, 6, []migration{steps[0], {5, 4, "cycle", steps[0].apply}}, 0, true},
		{"skip", 4, 7, []migration{{4, 7, "skip", steps[0].apply}}, 0, true},
		{"nil", 4, 5, []migration{{4, 5, "nil", nil}}, 0, true},
		{"unordered", 4, 7, []migration{steps[1], steps[0], steps[2]}, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan, err := planMigrations(tc.from, tc.target, tc.steps)
			if (err != nil) != tc.failure {
				t.Fatalf("plan = %v, %v", plan, err)
			}
			if !tc.failure && len(plan) != tc.count {
				t.Fatalf("steps = %d; want %d", len(plan), tc.count)
			}
		})
	}
}

func syntheticMigrations() []migration {
	var steps []migration
	for from := 4; from < 7; from++ {
		steps = append(steps, migration{from, from + 1, fmt.Sprintf("step-%d", from+1), func(ctx context.Context, tx *sql.Tx) error {
			var version, count int
			if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
				return err
			}
			if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM chain").Scan(&count); err != nil {
				return err
			}
			if version != from || count != from-4 {
				return fmt.Errorf("step ordering: version=%d count=%d", version, count)
			}
			_, err := tx.ExecContext(ctx, fmt.Sprintf("INSERT INTO chain VALUES(%d); CREATE TABLE step%d(value TEXT)", from+1, from+1))
			return err
		}})
	}
	return steps
}

func TestMigrationChain(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprintf("midchain_failure=%t", fail), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "chain.sqlite3")
			db := migrationTestDB(t, path, "CREATE TABLE chain(version INTEGER); PRAGMA user_version=4")
			steps := syntheticMigrations()
			cause := errors.New("injected mid-chain failure")
			if fail {
				apply := steps[1].apply
				steps[1].apply = func(ctx context.Context, tx *sql.Tx) error { return errors.Join(apply(ctx, tx), cause) }
			}
			report, err := migrateDatabase(t.Context(), db, path, 4, 7, steps, "CREATE TABLE latest(value TEXT)")
			if fail {
				if !errors.Is(err, cause) || !strings.Contains(err.Error(), report.BackupPath) {
					t.Fatalf("failure = %v; report = %+v", err, report)
				}
				inputCount(t, db, "SELECT COUNT(*) FROM chain", 0)
				inputCount(t, db, "SELECT COUNT(*) FROM sqlite_master WHERE name LIKE 'step%' OR name='latest'", 0)
				migrationVersion(t, db, 4)
				if report.Migrated || report.ToVersion != 4 {
					t.Fatalf("failed report: %+v", report)
				}
			} else {
				designError(t, err, nil)
				inputCount(t, db, "SELECT COUNT(*) FROM chain", 3)
				inputCount(t, db, "SELECT COUNT(*) FROM sqlite_master WHERE name LIKE 'step%' OR name='latest'", 4)
				migrationVersion(t, db, 7)
				if !report.Migrated || !reflect.DeepEqual(report.Steps, []string{"step-5", "step-6", "step-7"}) {
					t.Fatalf("report: %+v", report)
				}
			}
			inputCount(t, db, "PRAGMA foreign_keys", 1)
			version, err := inspectBackup(t.Context(), report.BackupPath)
			if err != nil || version != 4 {
				t.Fatalf("backup: %d, %v", version, err)
			}
			backup, err := openSnapshotSource(report.BackupPath, "ro")
			designError(t, err, nil)
			defer backup.Close()
			inputCount(t, backup, "SELECT COUNT(*) FROM chain", 0)
		})
	}
}

func migrationTestDB(t *testing.T, path, setup string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", writerDSN(path))
	designError(t, err, nil)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	_, err = db.Exec(setup)
	designError(t, err, nil)
	return db
}

func migrationVersion(t *testing.T, db *sql.DB, want int) {
	t.Helper()
	var version int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != want {
		t.Fatalf("version = %d, %v; want %d", version, err, want)
	}
}

func TestMigrationVerificationRollsBack(t *testing.T) {
	for _, tc := range []struct{ name, mutate, want string }{
		{"foreign_key", "INSERT INTO child VALUES(77)", "foreign_key_check"},
		{"quick", "PRAGMA ignore_check_constraints=ON; INSERT INTO checked VALUES(-1); PRAGMA ignore_check_constraints=OFF", "quick_check"},
		{"latest_schema", "INSERT INTO parent VALUES(1)", "apply latest schema"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "verify.sqlite3")
			db := migrationTestDB(t, path, `CREATE TABLE parent(id INTEGER PRIMARY KEY); CREATE TABLE child(parent_id REFERENCES parent(id)); CREATE TABLE checked(n INTEGER CHECK(n>0)); PRAGMA user_version=4`)
			steps := []migration{{4, 5, "corrupt", func(ctx context.Context, tx *sql.Tx) error { _, err := tx.ExecContext(ctx, tc.mutate); return err }}}
			latest := ""
			if tc.name == "latest_schema" {
				latest = "not SQL"
			}
			report, err := migrateDatabase(t.Context(), db, path, 4, 5, steps, latest)
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), report.BackupPath) {
				t.Fatalf("report=%+v error=%v", report, err)
			}
			migrationVersion(t, db, 4)
			for _, table := range []string{"parent", "child", "checked"} {
				inputCount(t, db, "SELECT COUNT(*) FROM "+table, 0)
			}
			inputCount(t, db, "PRAGMA foreign_keys", 1)
			_, err = inspectBackup(t.Context(), report.BackupPath)
			designError(t, err, nil)
		})
	}
}

func TestMigrationReadOnlyAndUnsupported(t *testing.T) {
	for _, version := range []int{3, 4, 6} {
		t.Run(fmt.Sprint(version), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "version.sqlite3")
			db := migrationTestDB(t, path, fmt.Sprintf("CREATE TABLE kept(value TEXT); INSERT INTO kept VALUES('original'); PRAGMA user_version=%d", version))
			_, err := OpenReadOnly(path)
			want := "theora db migrate"
			if version > schemaVersion {
				want = "newer Theora binary"
			}
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("read-only: %v", err)
			}
			if version != 4 {
				_, err = Open(path)
				if err == nil {
					t.Fatal("unsupported version opened")
				}
			}
			migrationVersion(t, db, version)
			inputCount(t, db, "SELECT COUNT(*) FROM kept WHERE value='original'", 1)
			paths, err := filepath.Glob(path + ".bak-*")
			if err != nil || len(paths) != 0 {
				t.Fatalf("unexpected backup: %v, %v", paths, err)
			}
		})
	}
}

func TestMigrationMalformedV4KeepsBackup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "malformed.sqlite3")
	db := migrationTestDB(t, path, "CREATE TABLE kept(value TEXT); INSERT INTO kept VALUES('original'); PRAGMA user_version=4")
	_, err := Open(path)
	paths, globErr := filepath.Glob(path + ".bak-v4-*")
	if err == nil || globErr != nil || len(paths) != 1 || !strings.Contains(err.Error(), paths[0]) {
		t.Fatalf("backups=%v, error=%v/%v", paths, err, globErr)
	}
	migrationVersion(t, db, 4)
	inputCount(t, db, "SELECT COUNT(*) FROM kept WHERE value='original'", 1)
	inputCount(t, db, "SELECT COUNT(*) FROM sqlite_master WHERE type='table'", 1)
}

func TestMigrationBackupFailureLeavesDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "backup.sqlite3")
	db := migrationTestDB(t, path, "CREATE TABLE chain(version INTEGER); PRAGMA user_version=4")
	report, err := migrateDatabase(t.Context(), db, filepath.Join(t.TempDir(), "absent", "db"), 4, 7, syntheticMigrations(), "")
	if err == nil || !strings.Contains(err.Error(), report.BackupPath) {
		t.Fatalf("%+v, %v", report, err)
	}
	migrationVersion(t, db, 4)
	inputCount(t, db, "SELECT COUNT(*) FROM chain", 0)
	inputCount(t, db, "PRAGMA foreign_keys", 1)
	if _, err := os.Stat(report.BackupPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}

func TestMigrationRealV5IntermediateContract(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chain.sqlite3")
	db := v4Fixture(t, path)
	steps := append([]migration{}, migrations...)
	steps = append(steps, migration{5, 6, "consume v5 objects", func(ctx context.Context, tx *sql.Tx) error {
		var triggers int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='trigger' AND name IN ('task_pause_stop','task_pause_state','task_pause_insert','design_draft_register_once','goal_room_delete')`).Scan(&triggers); err != nil {
			return err
		}
		if triggers != 5 {
			return fmt.Errorf("incomplete v5 intermediate schema: %d triggers", triggers)
		}
		_, err := tx.ExecContext(ctx, "DROP INDEX runs_task; CREATE TABLE v6_only(value TEXT)")
		return err
	}}, migration{6, 7, "consume v6 objects", func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO v6_only VALUES('kept through v7')")
		return err
	}})
	report, err := migrateDatabase(t.Context(), db, path, 4, 7, steps, "CREATE INDEX IF NOT EXISTS runs_task ON runs(goal_id, task_id)")
	designError(t, err, nil)
	if !report.Migrated || report.ToVersion != 7 || len(report.Steps) != 3 {
		t.Fatalf("report: %+v", report)
	}
	inputCount(t, db, "SELECT COUNT(*) FROM v6_only WHERE value='kept through v7'", 1)
	migrationVersion(t, db, 7)
}

func TestInitializeSchemaRechecksEmptyDatabase(t *testing.T) {
	for _, ddl := range []string{"CREATE TABLE unexpected(value TEXT)", "CREATE VIEW unexpected AS SELECT 1"} {
		t.Run(ddl, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "unversioned.sqlite3")
			db := migrationTestDB(t, path, ddl)
			if err := initializeSchema(t.Context(), db); err == nil {
				t.Fatal("initialized a nonempty unversioned database")
			}
			if s, err := Open(path); err == nil {
				s.Close()
				t.Fatal("opened a nonempty unversioned database")
			}
			migrationVersion(t, db, 0)
			inputCount(t, db, "SELECT COUNT(*) FROM sqlite_master WHERE name='unexpected'", 1)
			inputCount(t, db, "SELECT COUNT(*) FROM sqlite_master WHERE name='goals'", 0)
		})
	}
}
