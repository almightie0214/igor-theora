package store

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBackupRestoreRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "core.sqlite3")
	s, err := Open(path)
	designError(t, err, nil)
	defer s.Close()
	v4Exec(t, s.db, "PRAGMA wal_autocheckpoint=0; UPDATE run_control SET command_generation=17")
	wal, err := os.Stat(path + "-wal")
	if err != nil || wal.Size() == 0 {
		t.Fatalf("expected live WAL: %v", err)
	}
	backup, err := Backup(path, "")
	designError(t, err, nil)
	if !strings.HasPrefix(backup, path+".bak-v5-") {
		t.Fatal(backup)
	}
	version, err := inspectBackup(t.Context(), backup)
	if err != nil || version != 5 {
		t.Fatalf("backup: v%d, %v", version, err)
	}
	v4Exec(t, s.db, "UPDATE run_control SET command_generation=31")
	designError(t, s.Close(), nil)
	for _, suffix := range []string{"-wal", "-shm"} {
		designError(t, os.WriteFile(path+suffix, nil, 0600), nil)
	}
	report, err := Restore(path, backup)
	designError(t, err, nil)
	if !report.Restored || report.Version != 5 || report.BackupPath == "" || report.BackupPath == backup {
		t.Fatalf("report: %+v", report)
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(path + suffix); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("stale %s: %v", suffix, err)
		}
	}
	assertBackupGeneration(t, report.BackupPath, 31)
	assertBackupGeneration(t, backup, 17)
	assertBackupGeneration(t, path, 17)
	files, err := filepath.Glob(filepath.Join(filepath.Dir(path), ".theora-db-*"))
	if err != nil || len(files) != 0 {
		t.Fatalf("temporary files: %v, %v", files, err)
	}
}

func assertBackupGeneration(t *testing.T, path string, want int) {
	t.Helper()
	db, err := openSnapshotSource(path, "ro")
	designError(t, err, nil)
	defer db.Close()
	designError(t, quickCheck(t.Context(), db), nil)
	inputCount(t, db, "SELECT command_generation FROM run_control", int64(want))
}

func TestRestoreRejectsInvalidBackups(t *testing.T) {
	path := filepath.Join(t.TempDir(), "core.sqlite3")
	s, err := Open(path)
	designError(t, err, nil)
	v4Exec(t, s.db, "UPDATE run_control SET command_generation=41")
	designError(t, s.Close(), nil)
	before, err := os.ReadFile(path)
	designError(t, err, nil)
	for _, tc := range []struct {
		name    string
		content []byte
	}{
		{"empty", nil}, {"text", []byte("not SQLite")}, {"truncated", before[:100]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backup := filepath.Join(t.TempDir(), "bad.sqlite3")
			designError(t, os.WriteFile(backup, tc.content, 0600), nil)
			if report, err := Restore(path, backup); err == nil || report.Restored {
				t.Fatalf("%+v, %v", report, err)
			}
			after, err := os.ReadFile(path)
			designError(t, err, nil)
			if string(before) != string(after) {
				t.Fatal("invalid backup changed the live database")
			}
			paths, err := filepath.Glob(path + ".bak-*")
			if err != nil || len(paths) != 0 {
				t.Fatalf("invalid backup caused writes: %v, %v", paths, err)
			}
		})
	}
	assertBackupGeneration(t, path, 41)
}

func TestBackupOutputSafety(t *testing.T) {
	path := filepath.Join(t.TempDir(), "source.sqlite3")
	db := migrationTestDB(t, path, "CREATE TABLE kept(value TEXT); INSERT INTO kept VALUES('original'); PRAGMA user_version=4")
	output := filepath.Join(t.TempDir(), "keep.txt")
	designError(t, os.WriteFile(output, []byte("keep"), 0600), nil)
	for _, out := range []string{path, output, filepath.Join(t.TempDir(), "missing", "backup")} {
		if _, err := Backup(path, out); err == nil {
			t.Fatalf("accepted invalid output %s", out)
		}
	}
	contents, err := os.ReadFile(output)
	if err != nil || string(contents) != "keep" {
		t.Fatalf("output overwritten: %q, %v", contents, err)
	}
	inputCount(t, db, "SELECT COUNT(*) FROM kept WHERE value='original'", 1)
	if _, err := Restore(path, path); err == nil {
		t.Fatal("accepted self restore")
	}
	missing := filepath.Join(t.TempDir(), "absent.sqlite3")
	if _, err := Backup(missing, ""); err == nil {
		t.Fatal("backed up nonexistent database")
	}
	if _, err := os.Stat(missing); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("created source database", err)
	}
}

func TestRestoreAbsentDatabaseAndLegacyVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v4.sqlite3")
	db := v4Fixture(t, path)
	backup, err := Backup(path, filepath.Join(t.TempDir(), "archive.sqlite3"))
	designError(t, err, nil)
	destination := filepath.Join(t.TempDir(), "new", "core.sqlite3")
	report, err := Restore(destination, backup)
	designError(t, err, nil)
	if !report.Restored || report.Version != 4 || report.BackupPath != "" {
		t.Fatalf("report: %+v", report)
	}
	version, err := inspectBackup(t.Context(), destination)
	if version != 4 || err != nil {
		t.Fatalf("restored v%d, %v", version, err)
	}
	migrationVersion(t, db, 4)
	upgraded, err := Migrate(destination)
	designError(t, err, nil)
	if !upgraded.Migrated || upgraded.FromVersion != 4 || upgraded.ToVersion != 5 || len(upgraded.Steps) != 1 {
		t.Fatalf("upgrade: %+v", upgraded)
	}
	current, err := Migrate(destination)
	designError(t, err, nil)
	if current.Migrated || current.BackupPath != "" || current.FromVersion != 5 || current.ToVersion != 5 {
		t.Fatalf("idempotent: %+v", current)
	}
}

func TestRebuildEmptyAutoincrementTable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "empty.sqlite3")
	db := migrationTestDB(t, path, "CREATE TABLE items(id INTEGER PRIMARY KEY AUTOINCREMENT,value TEXT); INSERT INTO items VALUES(900,'deleted'); DELETE FROM items")
	tx, err := db.BeginTx(t.Context(), nil)
	designError(t, err, nil)
	defer tx.Rollback()
	designError(t, rebuildTable(t.Context(), tx, "items", "CREATE TABLE __migrate_items(id INTEGER PRIMARY KEY AUTOINCREMENT,value TEXT)", []string{"id", "value"}), nil)
	_, err = tx.Exec("INSERT INTO items(value) VALUES('next')")
	designError(t, err, nil)
	var id int
	designError(t, tx.QueryRow("SELECT id FROM items").Scan(&id), nil)
	if id != 901 {
		t.Fatalf("reused deleted identity: %d", id)
	}
}

func TestBackupPreservesUncheckpointedSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wal.sqlite3")
	db := migrationTestDB(t, path, "PRAGMA wal_autocheckpoint=0; CREATE TABLE rows(n INTEGER); INSERT INTO rows VALUES(9); PRAGMA user_version=7")
	tx, err := db.BeginTx(t.Context(), &sql.TxOptions{})
	designError(t, err, nil)
	defer tx.Rollback()
	_, err = tx.Exec("INSERT INTO rows VALUES(10)")
	designError(t, err, nil)
	backup, err := Backup(path, "")
	designError(t, err, nil)
	reader, err := openSnapshotSource(backup, "ro")
	designError(t, err, nil)
	defer reader.Close()
	inputCount(t, reader, "SELECT COUNT(*) FROM rows", 1)
	inputCount(t, reader, "SELECT n FROM rows", 9)
	migrationVersion(t, reader, 7)
}

func TestBackupRejectsSourceSidecars(t *testing.T) {
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		t.Run(suffix, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "source.sqlite3")
			db := migrationTestDB(t, path, "CREATE TABLE kept(value TEXT); INSERT INTO kept VALUES('original'); PRAGMA journal_mode=DELETE")
			if _, err := Backup(path, path+suffix); err == nil {
				t.Fatal("published backup at source sidecar")
			}
			if _, err := os.Stat(path + suffix); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("sidecar created: %v", err)
			}
			inputCount(t, db, "SELECT COUNT(*) FROM kept WHERE value='original'", 1)
		})
	}
}
