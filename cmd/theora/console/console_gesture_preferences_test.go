package console

import "testing"

func TestConsoleGesturePreferences(t *testing.T) {
	t.Parallel()
	runConsoleBrowser(t, consoleReadRoot, "console_gesture_preferences_test.mjs")
}
