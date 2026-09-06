package bridge

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNodeRunFileRejectsOversizeBeforeRuntimeSetup(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "oversize.json")
	if err := os.WriteFile(input, []byte("{}"+strings.Repeat(" ", 4<<20)+"{}"), 0600); err != nil {
		t.Fatal(err)
	}
	config := Config{DataDir: filepath.Join(dir, "data"), SpawnID: strings.Repeat("a", 32)}
	if err := RunNodeRunFile(context.Background(), config, input, io.Discard); err == nil {
		t.Fatal("oversize accepted")
	}
	if _, err := os.Stat(config.DataDir); !os.IsNotExist(err) {
		t.Fatal("oversize input entered runtime before rejection")
	}
}
