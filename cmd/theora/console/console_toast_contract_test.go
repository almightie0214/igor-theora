package console

import (
	"testing"
)

func TestConsoleToastJS(t *testing.T) {
	t.Parallel()
	runConsoleBrowser(t, consoleReadRoot, "console_toast_test.mjs")
}
