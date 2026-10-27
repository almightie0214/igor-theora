package main

import "testing"

func TestConsolePhotoViewer(t *testing.T) {
	runConsoleBrowser(t, consoleModuleDir(t, "console_photo_viewer_test.mjs", "rows_dom.mjs"), "console_photo_viewer_test.mjs")
}
