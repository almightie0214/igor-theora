package console

import "testing"

func TestConsoleDecisionTab(t *testing.T) {
	t.Parallel()
	runConsoleBrowser(t, consoleReadRoot, "console_decision_tab_test.mjs")
}
