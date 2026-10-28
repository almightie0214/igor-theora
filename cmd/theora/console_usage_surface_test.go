package main

import "testing"

func TestConsoleUsageSurface(t *testing.T) {
	dir := consoleModuleDir(t, "console_usage_surface_test.mjs", "restart_dom.mjs")
	runConsoleBrowser(t, dir, "console_usage_surface_test.mjs")
}
