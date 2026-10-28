package main

import "testing"

func TestConsoleGesturePreferences(t *testing.T) {
	dir := consoleModuleDir(t, "console_gesture_preferences_test.mjs", "console_dom_fixture.mjs")
	runConsoleBrowser(t, dir, "console_gesture_preferences_test.mjs")
}
