package console

import "testing"

func TestConsolePullRefresh(t *testing.T) {
	t.Parallel()
	runConsoleBrowser(t, consoleReadRoot, "console_pull_refresh_test.mjs")
}
