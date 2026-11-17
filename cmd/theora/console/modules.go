package console

import (
	"encoding/base64"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// PrepareModules writes the screen modules and top-level .mjs fixtures into dir.
// The modules and DOM fixture use the Korean language module for screen scenarios.
func PrepareModules(dir string, fixtureDirs ...string) error {
	// The embedded tree is rooted at the package directory, so its files land under console/.
	if err := os.MkdirAll(filepath.Join(dir, "console"), 0700); err != nil {
		return err
	}
	language := LanguageModule("ko")
	languageURL := "data:text/javascript;base64," + base64.StdEncoding.EncodeToString(language)
	table, err := AssetBytes(Files, "table.js")
	if err != nil {
		return err
	}
	table = []byte(strings.ReplaceAll(string(table), "'/static/lang.js'", "'"+languageURL+"'"))
	tableURL := "data:text/javascript;base64," + base64.StdEncoding.EncodeToString(table)
	err = fs.WalkDir(Files, ".", func(rel string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return moduleBundle(dir, rel, tableURL)
		}
		data, err := fs.ReadFile(Files, rel)
		if err != nil {
			return err
		}
		if rel == "table.js" {
			data = table
		}
		return os.WriteFile(filepath.Join(dir, "console", filepath.FromSlash(rel)), data, 0600)
	})
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "console", "lang.js"), language, 0600); err != nil {
		return err
	}
	for _, fixtureDir := range fixtureDirs {
		entries, err := os.ReadDir(fixtureDir)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			fixture := entry.Name()
			if entry.IsDir() || !strings.HasSuffix(fixture, ".mjs") {
				continue
			}
			data, err := os.ReadFile(filepath.Join(fixtureDir, fixture))
			if err != nil {
				return err
			}
			if fixture == "console_dom_fixture.mjs" {
				data = []byte(DOMLanguage(string(data), languageURL))
			}
			if err := os.WriteFile(filepath.Join(dir, fixture), data, 0600); err != nil {
				return err
			}
		}
	}
	return nil
}

// DOMLanguage supplies a leaf language module to the scenario's VM and data-URL modules.
func DOMLanguage(text, url string) string {
	text = strings.Replace(text, "const dataURL=text=>", "const languageURL='"+url+"';\nconst language=await import(languageURL);\nconst dataURL=text=>", 1)
	text = strings.Replace(text, "Buffer.from(text).toString('base64')", `Buffer.from(text.replaceAll("'/static/lang.js'",JSON.stringify(languageURL))).toString('base64')`, 1)
	return strings.Replace(text, "t:id=>id,langCode:'ko'", "t:language.t,langCode:language.langCode,languages:language.languages", 1)
}

func moduleBundle(dir, rel, tableURL string) error {
	if !strings.HasSuffix(rel, ".d") {
		return os.MkdirAll(filepath.Join(dir, "console", filepath.FromSlash(rel)), 0700)
	}
	name := strings.TrimSuffix(path.Base(rel), ".d")
	data, err := AssetBytes(Files, name)
	if err != nil {
		return err
	}
	if name == "design.js" || name == "views.js" {
		languageURL := "data:text/javascript;base64," + base64.StdEncoding.EncodeToString(LanguageModule("ko"))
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
