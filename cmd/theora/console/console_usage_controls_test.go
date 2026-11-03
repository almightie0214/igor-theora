package console

import "testing"

func TestConsoleUsageControls(t *testing.T) {
	t.Parallel()
	runConsoleBrowser(t, consoleReadRoot, "console_usage_controls_test.mjs")
}
