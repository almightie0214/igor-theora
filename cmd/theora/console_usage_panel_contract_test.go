package main

import (
	"testing"
)

func caseConsoleUsagePanelJS(t *testing.T) {
	runConsoleBrowser(t, consoleModuleDir(t, "console_usage_panel_test.mjs"), "console_usage_panel_test.mjs")
}
