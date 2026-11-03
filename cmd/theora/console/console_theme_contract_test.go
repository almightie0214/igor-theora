package console

import "testing"

func TestConsoleTheme(t *testing.T) {
	t.Parallel()
	runConsoleBrowser(t, consoleReadRoot, "console_theme_test.mjs")
}
