package main

import "testing"

func TestConsolePullRefresh(t *testing.T) {
	runConsoleBrowser(t, consoleReadRoot, "console_pull_refresh_test.mjs")
}
