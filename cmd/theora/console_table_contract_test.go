package main

import (
	"encoding/base64"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
)

func consoleModuleDir(t *testing.T, fixtures ...string) string {
	dir := t.TempDir()
	table := mustConsoleAsset(t, "table.js")
	tableURL := "data:text/javascript;base64," + base64.StdEncoding.EncodeToString([]byte(table))
	err := fs.WalkDir(consoleFiles, "console", func(rel string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return consoleModuleBundle(dir, rel, tableURL)
		}
		data, err := fs.ReadFile(consoleFiles, rel)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, filepath.FromSlash(rel)), data, 0600)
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

func consoleModuleBundle(dir, rel, tableURL string) error {
	if !strings.HasSuffix(rel, ".d") {
		return os.MkdirAll(filepath.Join(dir, filepath.FromSlash(rel)), 0700)
	}
	name := strings.TrimSuffix(path.Base(rel), ".d")
	data, err := consoleAssetBytes(consoleFiles, name)
	if err != nil {
		return err
	}
	if name == "views.js" {
		data = []byte(strings.Replace(string(data), "'./table.js'", "'"+tableURL+"'", 1))
	}
	if err := os.MkdirAll(filepath.Join(dir, "console"), 0700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "console", name), data, 0600); err != nil {
		return err
	}
	return fs.SkipDir
}
