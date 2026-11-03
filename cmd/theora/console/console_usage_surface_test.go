package console

import "testing"

func TestConsoleUsageSurface(t *testing.T) {
	t.Parallel()
	runConsoleBrowser(t, consoleReadRoot, "console_usage_surface_test.mjs")
}
