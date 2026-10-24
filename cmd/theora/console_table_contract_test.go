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
	languageURL := "data:text/javascript;base64," + base64.StdEncoding.EncodeToString(consoleLanguageModule("ko"))
	table := strings.ReplaceAll(mustConsoleAsset(t, "table.js"), "'/static/lang.js'", "'"+languageURL+"'")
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
		if rel == "console/table.js" {
			data = []byte(strings.ReplaceAll(string(data), "'/static/lang.js'", "'"+languageURL+"'"))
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
	writeTestFile(t, filepath.Join(dir, "console", "lang.js"), string(consoleLanguageModule("ko")))
	for _, fixture := range fixtures {
		if fixture == "console_dom_fixture.mjs" {
			languageDetailFixture(t, dir, consoleLanguageModule("ko"))
			break
		}
	}
	return dir
}

// A new scenario file is included by prefix, so it needs no list here.
func consoleScenarioDir(t *testing.T, prefix string, fixtures ...string) string {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	names := fixtures
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, ".mjs") {
			continue
		}
		names = append(names, name)
	}
	return consoleModuleDir(t, names...)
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
	if name == "design.js" {
		languageURL := "data:text/javascript;base64," + base64.StdEncoding.EncodeToString(consoleLanguageModule("ko"))
		data = []byte(strings.ReplaceAll(string(data), "'/static/lang.js'", "'"+languageURL+"'"))
	}
	if name == "views.js" {
		languageURL := "data:text/javascript;base64," + base64.StdEncoding.EncodeToString(consoleLanguageModule("ko"))
		text := strings.ReplaceAll(string(data), "'/static/lang.js'", "'"+languageURL+"'")
		data = []byte(strings.Replace(text, "'./table.js'", "'"+tableURL+"'", 1))
	}
	if err := os.MkdirAll(filepath.Join(dir, "console"), 0700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "console", name), data, 0600); err != nil {
		return err
	}
	return fs.SkipDir
}
