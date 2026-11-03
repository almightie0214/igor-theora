package console

import "testing"

func TestConsoleMouseGestures(t *testing.T) {
	t.Parallel()
	runConsoleBrowser(t, consoleReadRoot, "console_mouse_gestures_test.mjs")
}
