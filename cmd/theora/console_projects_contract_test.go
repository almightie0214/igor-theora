package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func writeConsoleSourceRegistry(t *testing.T, home string, entries []projectEntry) {
	path := filepath.Join(home, ".theora", "projects.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	for i := range entries {
		if entries[i].Name == "" {
			entries[i].Name = filepath.Base(entries[i].Path)
		}
	}
	data, err := json.Marshal(projectRegistry{Projects: entries})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}
