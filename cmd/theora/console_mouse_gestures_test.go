package main

import "testing"

func TestConsoleMouseGestures(t *testing.T) {
	dir := consoleModuleDir(t, "console_mouse_gestures_test.mjs", "console_dom_fixture.mjs", "console_compose_fixture.mjs")
	runConsoleBrowser(t, dir, "console_mouse_gestures_test.mjs")
}
