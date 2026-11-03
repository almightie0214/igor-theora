package console

import "testing"

func TestConsolePhotoViewer(t *testing.T) {
	t.Parallel()
	runConsoleBrowser(t, consoleReadRoot, "console_photo_viewer_test.mjs")
}
