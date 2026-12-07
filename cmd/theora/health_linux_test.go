package main_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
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

// The notification object is a pipe in the home; a folder in its place breaks it.
func TestConsoleHealthAfterNotificationFailure(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	blockStoreNotification(t, home)
	c := startHomeConsole(t, home, profile)
	db := c.db
	_, err := db.AddTask("repo", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	var health struct {
		OK    bool
		Error string `json:"notification_error"`
	}
	raw := c.check("GET", "/api/health", "", "", nil, 200)
	if err := json.Unmarshal([]byte(raw), &health); err != nil || health.OK || health.Error == "" {
		t.Fatal(raw, err)
	}
}
