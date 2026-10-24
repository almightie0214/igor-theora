package main

import (
	"testing"
)

func caseConsoleToastJS(t *testing.T) {
	testHome(t)
	runConsoleBrowser(t, consoleModuleDir(t, "console_toast_test.mjs", "console_dom_fixture.mjs"), "console_toast_test.mjs")
}
