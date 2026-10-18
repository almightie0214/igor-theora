package main

import (
	"testing"
)

func caseConsoleToastJS(t *testing.T) {
	runConsoleBrowser(t, consoleModuleDir(t, "console_toast_test.mjs", "console_project_route_test.mjs"), "console_toast_test.mjs")
}
