package console

import (
	"testing"
)

func TestConsoleUsagePanelJS(t *testing.T) {
	t.Parallel()
	runConsoleBrowser(t, consoleReadRoot, "console_usage_panel_test.mjs")
}
