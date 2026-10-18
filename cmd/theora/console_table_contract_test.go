package main

import (
	"encoding/base64"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func consoleModuleDir(t *testing.T, fixtures ...string) string {
	dir := t.TempDir()
	table := mustConsoleAsset(t, "table.js")
	tableURL := "data:text/javascript;base64," + base64.StdEncoding.EncodeToString([]byte(table))
	err := fs.WalkDir(consoleFiles, "console", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		target := filepath.Join(dir, filepath.FromSlash(path))
		if entry.IsDir() {
			return os.MkdirAll(target, 0700)
		}
		data, err := consoleFiles.ReadFile(path)
		if err != nil {
			return err
		}
		if path == "console/views.js" {
			data = []byte(strings.Replace(string(data), "'./table.js'", "'"+tableURL+"'", 1))
		}
		return os.WriteFile(target, data, 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, fixture := range fixtures {
		data, err := os.ReadFile(fixture)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, fixture), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}
