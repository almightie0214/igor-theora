//theora:reads web/index.html web/vite.config.ts web/package-lock.json web/src/main.tsx

package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/almightie0214/igor-theora/cmd/theora/console"
)

func assertConsoleIndexPage(t *testing.T, page *httptest.ResponseRecorder, path, index string) {
	t.Helper()
	if page.Code != 200 || page.Body.String() != index || page.Header().Get("Content-Security-Policy") != console.IndexCSP() || page.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%s page: %d %v", path, page.Code, page.Header())
	}
}

func caseConsoleTaskAddress(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	h := uiHandler(s, dir, "127.0.0.1:1234", "127.0.0.1:1")
	index := consoleIndex(t, dir)
	for _, path := range []string{"/task/G-1/T-1", "/decisions", "/inbox", "/goal/G-1", "/goal/stop"} {
		assertConsoleIndexPage(t, consoleStatus(t, h, "GET", path, ""), path, index)
		post := consoleStatus(t, h, "POST", path, "")
		if post.Code != http.StatusMethodNotAllowed || post.Header().Get("Allow") != "GET" {
			t.Fatalf("post %s: %d %v", path, post.Code, post.Header())
		}
	}
	// Goal slugs matching POST command names still open their GET workspace while preserving POST writes.
	for _, path := range []string{"/goal/add", "/goal/close", "/goal/revert"} {
		assertConsoleIndexPage(t, consoleStatus(t, h, "GET", path, ""), path, index)
		if post := consoleStatus(t, h, "POST", path, ""); post.Code != http.StatusBadRequest {
			t.Fatalf("post %s: %d %q", path, post.Code, post.Body.String())
		}
		if put := consoleStatus(t, h, "PUT", path, ""); put.Code != http.StatusMethodNotAllowed || put.Header().Get("Allow") != "GET, POST" {
			t.Fatalf("put %s: %d %v", path, put.Code, put.Header())
		}
	}
	for _, name := range []string{"", "G-1/", "/T-1", "G-1/T-1/extra", "g/t"} {
		if _, err := taskReference(name); err == nil {
			t.Fatalf("name %q should be rejected", name)
		}
		if missing := consoleStatus(t, h, "GET", "/task/"+name, ""); missing.Code != http.StatusNotFound {
			t.Fatalf("rejected %q: %d", name, missing.Code)
		}
	}
	for _, path := range []string{"/task/G-1", "/task/G-1/T-1/x", "/goal/", "/goal/G-1/extra"} {
		if missing := consoleStatus(t, h, "GET", path, ""); missing.Code != http.StatusNotFound {
			t.Fatalf("%s: %d", path, missing.Code)
		}
	}
}

func TestConsoleStartupWithoutWebBuild(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	previous := consoleFiles
	consoleFiles = fstest.MapFS{"dist/.keep": {}}
	t.Cleanup(func() { consoleFiles = previous })

	// Occupy a port to prove build validation fails before listening or reporting port contention.
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	designOK(t, err)
	defer busy.Close()
	address := busy.Addr().String()

	if err := uiAtAddress(contractContext(t), dir, address, ""); !errors.Is(err, console.ErrNoWebBuild) || err.Error() != "웹 빌드 없음" {
		t.Fatalf("uiAtAddress error = %v, want %v", err, console.ErrNoWebBuild)
	}
	ctx, cancel := context.WithCancel(contractContext(t))
	defer cancel()
	control := newConsoleControl(ctx, dir, "", newConsoleSignals(ctx))
	if _, err := serveConsoleControl(ctx, cancel, s, dir, address, "", control, uiUpdateAfter); !errors.Is(err, console.ErrNoWebBuild) {
		t.Fatalf("serveConsoleControl error = %v, want %v", err, console.ErrNoWebBuild)
	}
	if _, _, err := (uicheck{}).serve(contractContext(t), s, dir, ""); !errors.Is(err, console.ErrNoWebBuild) {
		t.Fatalf("uicheck.serve error = %v, want %v", err, console.ErrNoWebBuild)
	}
	page := consoleStatus(t, uiHandler(s, dir, "127.0.0.1:1234", ""), "GET", "/", "")
	if page.Code != http.StatusServiceUnavailable || !strings.Contains(page.Body.String(), "웹 빌드 없음") {
		t.Fatalf("GET / without build = %d %q", page.Code, page.Body.String())
	}
}

func consoleStatus(t *testing.T, h http.Handler, method, path, accept string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "http://localhost:1234"+path, nil)
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	out := httptest.NewRecorder()
	h.ServeHTTP(out, req)
	return out
}
