package main

import "testing"

func TestConsoleDecisionList(t *testing.T) {
	dir := consoleModuleDir(t, "console_decision_list_test.mjs", "console_dom_fixture.mjs")
	runConsoleBrowser(t, dir, "console_decision_list_test.mjs")
}
