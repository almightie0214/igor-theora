package main

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/cmd/theora/console"
)

func TestLanguageDetail(t *testing.T) {
	testHome(t)
	for _, code := range []string{"ko", "en"} {
		t.Run(code, func(t *testing.T) {
			dir := consoleModuleDir(t, "console_language_detail_test.mjs", "console_dom_fixture.mjs")
			module := console.LanguageModule(code)
			writeTestFile(t, filepath.Join(dir, "console", "lang.js"), string(module))
			page, err := console.LanguagePage([]byte(mustConsoleAsset(t, "index.html")), code)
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
	data, err := os.ReadFile("console/console_dom_fixture.mjs")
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
	writeTestFile(t, path, console.DOMLanguage(string(data), url))
}
