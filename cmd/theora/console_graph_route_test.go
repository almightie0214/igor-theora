package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Executable geometry and DOM assertions use the shipped modules and fixed ELK.
func TestConsoleGraphRouteAsset(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	h := uiHandler(s, dir, "127.0.0.1:1234", "127.0.0.1:1")
	for _, asset := range []struct{ name, media string }{
		{"graph.js", "text/javascript; charset=utf-8"}, {"elk.bundled.js", "text/javascript; charset=utf-8"}, {"elk-license.txt", "text/plain; charset=utf-8"},
	} {
		r := httptest.NewRecorder()
		h.ServeHTTP(r, httptest.NewRequest(http.MethodGet, "http://localhost:1234/static/"+asset.name, nil))
		if r.Code != http.StatusOK || r.Header().Get("Content-Type") != asset.media || r.Body.String() != mustConsoleAsset(t, asset.name) {
			t.Fatalf("%s: status=%d MIME=%s", asset.name, r.Code, r.Header().Get("Content-Type"))
		}
		if !uiKnownPath("/static/" + asset.name) {
			t.Fatal("not known", asset.name)
		}
	}
	license := mustConsoleAsset(t, "elk-license.txt")
	for _, text := range []string{"0.12.0", "Eclipse Public License", "1222e44f953ce7746af23801e723708f8e6f436b8b377a6a5fc7552f34a307b3"} {
		if !strings.Contains(license, text) {
			t.Fatal("ELK license missing", text)
		}
	}
	for _, path := range []string{"console_graph_test.mjs", "elk.js", "unknown.txt"} {
		r := httptest.NewRecorder()
		h.ServeHTTP(r, httptest.NewRequest(http.MethodGet, "http://localhost:1234/static/"+path, nil))
		if r.Code != http.StatusNotFound {
			t.Fatalf("unknown asset served: %s %d", path, r.Code)
		}
	}
}

func TestConsoleGraphScrollNotStored(t *testing.T) {
	board := consoleTextSection(t, mustConsoleAsset(t, "console.js"), "async function graphBoard()", "function paintGraphSelection()")
	if strings.Contains(board, "localStorage") {
		t.Fatal("graph scroll must not be stored")
	}
}
