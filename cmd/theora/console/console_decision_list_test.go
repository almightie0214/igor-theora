package console

import "testing"

func TestConsoleDecisionList(t *testing.T) {
	t.Parallel()
	runConsoleBrowser(t, consoleReadRoot, "console_decision_list_test.mjs")
}
