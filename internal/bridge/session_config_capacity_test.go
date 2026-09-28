package bridge

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSessionConfigRejectsRemovedCapacity(t *testing.T) {
	for _, field := range []string{"Capacity", "Concurrency", "ExecutionCapacity"} {
		path := filepath.Join(t.TempDir(), field+".json")
		raw := `{"API":{"Project":"project"},"` + field + `":1}`
		if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := readSessionConfig(path); err == nil {
			t.Fatalf("removed %s field was accepted", field)
		}
	}
}
