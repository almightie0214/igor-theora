package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestMain owns this immutable tree; file-writing fixtures take a private copy.
var consoleReadRoot string

func consoleModuleDir(t *testing.T, fixtures ...string) string {
	dir := t.TempDir()
	if err := os.CopyFS(filepath.Join(dir, "console"), os.DirFS(filepath.Join(consoleReadRoot, "console"))); err != nil {
		t.Fatal(err)
	}
	for _, fixture := range fixtures {
		data, err := os.ReadFile(filepath.Join(consoleReadRoot, fixture))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, fixture), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}
