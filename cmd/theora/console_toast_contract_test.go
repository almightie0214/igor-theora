package main

import (
	"testing"
)

func caseConsoleToastJS(t *testing.T) {
	testHome(t)
	runConsoleBrowser(t, consoleReadRoot, "console_toast_test.mjs")
}
