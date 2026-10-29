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

func consolePrepareModules(dir string) error {
	language := consoleLanguageModule("ko")
	languageURL := "data:text/javascript;base64," + base64.StdEncoding.EncodeToString(language)
	table, err := consoleAssetBytes(consoleFiles, "table.js")
	if err != nil {
		return err
	}
	table = []byte(strings.ReplaceAll(string(table), "'/static/lang.js'", "'"+languageURL+"'"))
	tableURL := "data:text/javascript;base64," + base64.StdEncoding.EncodeToString(table)
	err = fs.WalkDir(consoleFiles, "console", func(rel string, entry fs.DirEntry, err error) error {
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
			data = table
		}
		return os.WriteFile(filepath.Join(dir, filepath.FromSlash(rel)), data, 0600)
	})
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "console", "lang.js"), language, 0600); err != nil {
		return err
	}
	entries, err := os.ReadDir(".")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		fixture := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(fixture, ".mjs") {
			continue
		}
		data, err := os.ReadFile(fixture)
		if err != nil {
			return err
		}
		if fixture == "console_dom_fixture.mjs" {
			data = []byte(consoleDOMLanguage(string(data), languageURL))
		}
		if err := os.WriteFile(filepath.Join(dir, fixture), data, 0600); err != nil {
			return err
		}
	}
	return nil
}

func consoleDOMLanguage(text, url string) string {
	text = strings.Replace(text, "const dataURL=text=>", "const languageURL='"+url+"';\nconst language=await import(languageURL);\nconst dataURL=text=>", 1)
	text = strings.Replace(text, "Buffer.from(text).toString('base64')", `Buffer.from(text.replaceAll("'/static/lang.js'",JSON.stringify(languageURL))).toString('base64')`, 1)
	return strings.Replace(text, "t:id=>id,langCode:'ko'", "t:language.t,langCode:language.langCode,languages:language.languages", 1)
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
	if name == "design.js" || name == "views.js" {
		languageURL := "data:text/javascript;base64," + base64.StdEncoding.EncodeToString(consoleLanguageModule("ko"))
		data = []byte(strings.ReplaceAll(string(data), "'/static/lang.js'", "'"+languageURL+"'"))
	}
	if name == "views.js" {
		data = []byte(strings.Replace(string(data), "'./table.js'", "'"+tableURL+"'", 1))
	}
	if err := os.WriteFile(filepath.Join(dir, "console", name), data, 0600); err != nil {
		return err
	}
	return fs.SkipDir
}
