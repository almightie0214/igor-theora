package main_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/store"
)

func blockStoreNotification(t *testing.T, home string) {
	t.Helper()
	db, err := store.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	pipes, err := filepath.Glob(filepath.Join(home, "data", "event-*"))
	if err != nil || len(pipes) != 1 {
		t.Fatalf("event pipe: %v %v", pipes, err)
	}
	if err := os.Remove(pipes[0]); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(pipes[0], 0700); err != nil {
		t.Fatal(err)
	}
}
