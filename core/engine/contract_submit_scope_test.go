package engine

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func scopeSQL(t *testing.T, f *fixture, query string, args ...any) {
	db, err := sql.Open("sqlite", filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}
