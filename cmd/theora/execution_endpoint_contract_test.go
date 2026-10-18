package main

import (
	"context"
	"database/sql"
	"github.com/almightie0214/igor-theora/core/store"
	"path/filepath"
	"testing"
)

func executionTestProject(t *testing.T) (string, *store.Store) {
	dir := t.TempDir()
	configProject(t, dir)
	s, err := store.Open(filepath.Join(dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	if _, err := s.SetRunControl(context.Background(), store.RunControl{Mode: store.ControlStopped}, nil); err != nil {
		t.Fatal(err)
	}
	setEndpointContract(t, dir, 1)
	return dir, s
}

func setEndpointContract(t *testing.T, dir string, contract int) {
	db, err := sql.Open("sqlite", filepath.Join(dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec("UPDATE run_control SET execution_contract=? WHERE id=1", contract)
	if closeErr := db.Close(); err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
}
