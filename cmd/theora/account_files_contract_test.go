package main

import (
	"os"
	"path/filepath"
	"testing"
)

func writeOrder(t *testing.T, dir, value string) {
	if err := os.WriteFile(filepath.Join(dir, "accounts.json"), []byte(value), 0600); err != nil {
		t.Fatal(err)
	}
}
