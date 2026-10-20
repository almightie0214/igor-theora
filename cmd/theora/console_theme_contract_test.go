package main

import "testing"

func TestConsoleTheme(t *testing.T) {
	runConsoleBrowser(t, consoleModuleDir(t, "console_theme_test.mjs", "console_project_route_test.mjs"), "console_theme_test.mjs")
}
