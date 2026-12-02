//theora:reads core/store/testdata/schema_v4.sql

package main

import (
	"bytes"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestDBArguments(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{
		{"db", "backup"}, {"db", "backup", "--out", "saved.sqlite3"},
		{"db", "migrate", "--home"}, {"db", "restore", "saved.sqlite3", "--project", "tree"},
		{"--home", "db", "backup"}, {"db", "migrate", "--home=false"},
	} {
		if _, err := parseArguments(args, dir); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	for _, args := range [][]string{
		{"db"}, {"db", "unknown"}, {"db", "backup", "extra"}, {"db", "restore"},
		{"db", "restore", "one", "two"}, {"db", "migrate", "--out", "save"},
		{"db", "backup", "--home", "--project", dir}, {"db", "backup", "--out", " "},
		{"db", "backup", "--home=false", "--project", dir}, {"db", "backup", "--out="},
		{"db", "restore", " "}, {"status", "--home"}, {"db", "migrate", "--raw"},
	} {
		var out, stderr bytes.Buffer
		if code := execute(t.Context(), args, dir, &out, &stderr, ""); code != 2 || stderr.Len() == 0 {
			t.Fatalf("%v: code=%d stdout=%s stderr=%s", args, code, &out, &stderr)
		}
	}
}

func TestDBMigrate(t *testing.T) {
	for _, home := range []bool{false, true} {
		t.Run(map[bool]string{false: "project", true: "home"}[home], func(t *testing.T) {
			testHome(t)
			cwd := t.TempDir()
			root := filepath.Join(cwd, "project dir", ".theora")
			args := []string{"db", "migrate", "--project", "project dir"}
			if home {
				var err error
				root, err = config.HomeDir()
				designOK(t, err)
				args = []string{"db", "migrate", "--home"}
			}
			path := filepath.Join(root, "data", "core.sqlite3")
			dbV4Fixture(t, path)
			backupArgs := append([]string{"db", "backup", "--out", "before.sqlite3"}, args[2:]...)
			dbInvokeOK(t, cwd, backupArgs...)
			compareEqual(t, dbInt(t, filepath.Join(cwd, "before.sqlite3"), "PRAGMA user_version"), 4)
			compareEqual(t, dbInt(t, path, "PRAGMA user_version"), 4)
			output := dbInvokeOK(t, cwd, args...)
			for _, want := range []string{"Migrated: v4 -> v5", "Steps:", "Backup: " + path + ".bak-v4-"} {
				if !strings.Contains(output, want) {
					t.Fatalf("missing %q: %s", want, output)
				}
			}
			compareEqual(t, dbInt(t, path, "PRAGMA user_version"), 5)
			compareEqual(t, dbInt(t, path, "SELECT command_generation FROM run_control"), 19)
			backups, err := filepath.Glob(path + ".bak-v4-*")
			designOK(t, err)
			if len(backups) != 1 {
				t.Fatal(backups)
			}
			compareEqual(t, dbInt(t, backups[0], "PRAGMA user_version"), 4)
			if output = dbInvokeOK(t, cwd, args...); !strings.Contains(output, "Schema v5 is current.") {
				t.Fatal(output)
			}
			unchanged, err := filepath.Glob(path + ".bak-v4-*")
			designOK(t, err)
			compareEqual(t, unchanged, backups)
		})
	}
}

func TestDBBackupRestore(t *testing.T) {
	testHome(t)
	cwd := t.TempDir()
	path := filepath.Join(cwd, ".theora", "data", "core.sqlite3")
	s, err := store.Open(path)
	designOK(t, err)
	designOK(t, s.Close())
	dbExec(t, path, "UPDATE run_control SET command_generation=17")
	backup := filepath.Join(cwd, "saved snapshot.sqlite3")
	if output := dbInvokeOK(t, cwd, "db", "backup", "--out", "saved snapshot.sqlite3"); !strings.Contains(output, backup) {
		t.Fatal(output)
	}
	dbExec(t, path, "UPDATE run_control SET command_generation=23")
	output := dbInvokeOK(t, cwd, "db", "restore", "saved snapshot.sqlite3")
	for _, want := range []string{"Restored: " + path, "Schema: v5", "Safety backup: " + path} {
		if !strings.Contains(output, want) {
			t.Fatalf("missing %q: %s", want, output)
		}
	}
	compareEqual(t, dbInt(t, path, "SELECT command_generation FROM run_control"), 17)
	defaultBackup := strings.TrimSpace(strings.TrimPrefix(dbInvokeOK(t, cwd, "db", "backup"), "Backup: "))
	if !strings.HasPrefix(defaultBackup, path+".bak-v5-") {
		t.Fatal(defaultBackup)
	}
	compareEqual(t, dbInt(t, defaultBackup, "SELECT command_generation FROM run_control"), 17)
	designOK(t, os.WriteFile(filepath.Join(cwd, "corrupt.sqlite3"), []byte("not SQLite"), 0600))
	var out, stderr bytes.Buffer
	code := execute(t.Context(), []string{"db", "restore", "corrupt.sqlite3"}, cwd, &out, &stderr, "")
	if code != 1 || stderr.Len() == 0 {
		t.Fatal(code, &out, &stderr)
	}
	compareEqual(t, dbInt(t, path, "SELECT command_generation FROM run_control"), 17)
}

func TestDBExecutionErrors(t *testing.T) {
	testHome(t)
	cwd := t.TempDir()
	for _, args := range [][]string{
		{"db", "backup"}, {"db", "restore", "missing.sqlite3"},
	} {
		var out, stderr bytes.Buffer
		if code := execute(t.Context(), args, cwd, &out, &stderr, ""); code != 1 || stderr.Len() == 0 {
			t.Fatalf("%v: %d %s %s", args, code, &out, &stderr)
		}
	}
}

func dbV4Fixture(t *testing.T, path string) {
	t.Helper()
	ddl, err := os.ReadFile(filepath.Join(repoRoot(), "core", "store", "testdata", "schema_v4.sql"))
	designOK(t, err)
	designOK(t, os.MkdirAll(filepath.Dir(path), 0700))
	dbExec(t, path, string(ddl)+"\nUPDATE run_control SET command_generation=19;")
}

func dbExec(t *testing.T, path, query string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	designOK(t, err)
	defer db.Close()
	_, err = db.ExecContext(t.Context(), query)
	designOK(t, err)
}

func dbInt(t *testing.T, path, query string) int {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	designOK(t, err)
	defer db.Close()
	var value int
	designOK(t, db.QueryRowContext(t.Context(), query).Scan(&value))
	return value
}

func dbInvokeOK(t *testing.T, cwd string, args ...string) string {
	t.Helper()
	var out, stderr bytes.Buffer
	if code := execute(t.Context(), args, cwd, &out, &stderr, ""); code != 0 || stderr.Len() != 0 {
		t.Fatalf("%v: %d %s %s", args, code, &out, &stderr)
	}
	return out.String()
}

func TestDBHelp(t *testing.T) {
	var out, stderr bytes.Buffer
	if code := execute(t.Context(), []string{"help"}, t.TempDir(), &out, &stderr, ""); code != 0 {
		t.Fatal(code, &stderr)
	}
	for _, want := range []string{"theora db backup", "theora db migrate", "theora db restore", "--home | --project <dir>"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("help missing %q: %s", want, &out)
		}
	}
}
