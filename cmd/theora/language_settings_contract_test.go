package main

import (
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/cmd/theora/console"
)

func TestLanguageSettings(t *testing.T) {
	testHome(t)
	for _, code := range []string{"ko", "en"} {
		t.Run(code, func(t *testing.T) {
			dir := consoleModuleDir(t, "console_language_settings_test.mjs", "console_dom_fixture.mjs")
			module := console.LanguageModule(code)
			writeTestFile(t, filepath.Join(dir, "console", "lang.js"), string(module))
			page, err := console.LanguagePage([]byte(mustConsoleAsset(t, "index.html")), code)
			if err != nil {
				t.Fatal(err)
			}
			writeTestFile(t, filepath.Join(dir, "console", "index.html"), string(page))
			languageDetailFixture(t, dir, module)
			runConsoleBrowser(t, dir, "console_language_settings_test.mjs", code)
		})
	}
}
