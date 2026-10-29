package main

import "testing"

func TestConsoleTheme(t *testing.T) {
	testHome(t)
	runConsoleBrowser(t, consoleReadRoot, "console_theme_test.mjs")
}
