package main

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLanguageDetail(t *testing.T) {
	testHome(t)
	for _, code := range []string{"ko", "en"} {
		t.Run(code, func(t *testing.T) {
			dir := consoleModuleDir(t, "console_language_detail_test.mjs", "console_dom_fixture.mjs")
			module := consoleLanguageModule(code)
			writeTestFile(t, filepath.Join(dir, "console", "lang.js"), string(module))
			page, err := consoleLanguagePage([]byte(mustConsoleAsset(t, "index.html")), code)
			if err != nil {
				t.Fatal(err)
			}
			writeTestFile(t, filepath.Join(dir, "console", "index.html"), string(page))
			languageDetailFixture(t, dir, module)
			runConsoleBrowser(t, dir, "console_language_detail_test.mjs", code)
		})
	}
}

// Supply the server's leaf language module to both the VM shell and data-URL modules.
func languageDetailFixture(t *testing.T, dir string, module []byte) {
	path := filepath.Join(dir, "console_dom_fixture.mjs")
	data, err := os.ReadFile("console_dom_fixture.mjs")
	if err != nil {
		t.Fatal(err)
	}
	url := "data:text/javascript;base64," + base64.StdEncoding.EncodeToString(module)
	table := strings.ReplaceAll(mustConsoleAsset(t, "table.js"), "'/static/lang.js'", "'"+url+"'")
	writeTestFile(t, filepath.Join(dir, "console", "table.js"), table)
	tableURL := "data:text/javascript;base64," + base64.StdEncoding.EncodeToString([]byte(table))
	views := strings.ReplaceAll(mustConsoleAsset(t, "views.js"), "'/static/lang.js'", "'"+url+"'")
	views = strings.Replace(views, "'./table.js'", "'"+tableURL+"'", 1)
	writeTestFile(t, filepath.Join(dir, "console", "views.js"), views)
	text := strings.Replace(string(data), "const dataURL=text=>", "const languageURL='"+url+"';\nconst language=await import(languageURL);\nconst dataURL=text=>", 1)
	text = strings.Replace(text, "Buffer.from(text).toString('base64')", `Buffer.from(text.replaceAll("'/static/lang.js'",JSON.stringify(languageURL))).toString('base64')`, 1)
	text = strings.Replace(text, "t:id=>id,langCode:'ko'", "t:language.t,langCode:language.langCode,languages:language.languages", 1)
	writeTestFile(t, path, text)
}
