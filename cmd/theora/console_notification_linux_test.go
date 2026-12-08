package main_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/internal/testdir"
)

// A regular file in place of the console's FIFO prevents notification delivery.
func consoleBlockNotification(t *testing.T, home, profile string) string {
	t.Helper()
	startConsole(t, home, profile, "").stop()
	dir := filepath.Join(home, "data")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Type()&os.ModeNamedPipe != 0 {
			path := filepath.Join(dir, entry.Name())
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			testdir.Write(t, path, "occupied")
			return "FIFO"
		}
	}
	t.Fatal("no notification FIFO in the test home")
	return ""
}
