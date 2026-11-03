package console

import "testing"

func TestConsoleUsageCharts(t *testing.T) {
	t.Parallel()
	runConsoleBrowser(t, consoleReadRoot, "console_usage_charts_test.mjs")
}
