package main

import "testing"

func TestConsoleTheme(t *testing.T) {
	testHome(t)
	runConsoleBrowser(t, consoleModuleDir(t, "console_theme_test.mjs", "console_dom_fixture.mjs"), "console_theme_test.mjs")
}
