package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/almightie0214/igor-theora/cmd/theora/console"
)

func TestConsoleGestureSettings(t *testing.T) {
	testHome(t)
	handler := uiHandler(nil, "", "127.0.0.1:1234", "")
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		r := httptest.NewRequest(method, "http://localhost:1234/settings/gestures", nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if method == http.MethodGet {
			if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "text/html; charset=utf-8" || w.Header().Get("Content-Security-Policy") != console.IndexCSP() {
				t.Fatalf("gesture shell: %d %v", w.Code, w.Header())
			}
		} else if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != "GET" {
			t.Fatalf("gesture POST: %d %v", w.Code, w.Header())
		}
	}
	dir := consoleModuleDir(t, "console_gesture_settings_test.mjs", "console_dom_fixture.mjs")
	runConsoleBrowser(t, dir, "console_gesture_settings_test.mjs")
}
