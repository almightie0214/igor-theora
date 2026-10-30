package main

import "testing"

func TestConsoleDecisionTab(t *testing.T) {
	dir := consoleModuleDir(t, "console_decision_tab_test.mjs", "console_dom_fixture.mjs")
	runConsoleBrowser(t, dir, "console_decision_tab_test.mjs")
}
