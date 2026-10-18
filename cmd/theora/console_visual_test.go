package main

import (
	"net/http"
	"net/http/httptest"
	"os/exec"
	"testing"
)

func TestConsoleVisualRoute(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	h := uiHandler(s, dir, "127.0.0.1:1234", "127.0.0.1:1")
	asset, err := consoleFiles.ReadFile("console/visual.html")
	if err != nil {
		t.Fatal(err)
	}
	const policy = "sandbox allow-scripts; default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; font-src data:"
	for _, host := range []string{"localhost:1234", "127.0.0.1:1234"} {
		out := httptest.NewRecorder()
		h.ServeHTTP(out, httptest.NewRequest("GET", "http://"+host+"/visual", nil))
		if out.Code != http.StatusOK || out.Header().Get("Content-Type") != "text/html; charset=utf-8" || out.Body.String() != string(asset) || out.Header().Get("Content-Security-Policy") != policy {
			t.Fatalf("visual: %d %v %s", out.Code, out.Header(), out.Body)
		}
	}
	for _, path := range []string{"/", "/static/console.js"} {
		out := consoleStatus(t, h, "GET", path, "")
		if out.Code != http.StatusOK || out.Header().Get("Content-Security-Policy") != "default-src 'self'" {
			t.Fatalf("%s: %d %v", path, out.Code, out.Header())
		}
	}
	out := httptest.NewRecorder()
	h.ServeHTTP(out, httptest.NewRequest("GET", "http://foreign.test:1234/visual", nil))
	if out.Code != http.StatusForbidden || out.Header().Get("Content-Security-Policy") != "default-src 'self'" {
		t.Fatalf("foreign host: %d %v", out.Code, out.Header())
	}
	out = consoleStatus(t, h, "POST", "/visual", "")
	if out.Code != http.StatusMethodNotAllowed || out.Header().Get("Allow") != "GET" {
		t.Fatalf("visual method: %d %v", out.Code, out.Header())
	}
	t.Log("/visual: both local hosts 200, exact HTML/CSP; console CSP unchanged; foreign host 403; POST 405")
}

func TestConsoleVisualBlocksJS(t *testing.T) {
	consoleVisualJS(t, "blocks")
}

func TestConsoleVisualHeight(t *testing.T) {
	consoleVisualJS(t, "height")
}

func TestConsoleMarkdownEscapes(t *testing.T) {
	consoleVisualJS(t, "markdown")
}

func consoleVisualJS(t *testing.T, mode string) {
	out, err := exec.Command("node", "console_visual_test.mjs", mode).CombinedOutput()
	t.Log(string(out))
	if err != nil {
		t.Fatal(err)
	}
}
