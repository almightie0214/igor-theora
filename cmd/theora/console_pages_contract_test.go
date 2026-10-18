package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func caseConsoleTaskAddress(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	h := uiHandler(s, dir, "127.0.0.1:1234", "127.0.0.1:1")
	index := consoleIndex(t, dir)
	page := consoleStatus(t, h, "GET", "/task/g/t", "")
	if page.Code != 200 || page.Body.String() != index || page.Header().Get("Content-Security-Policy") != "default-src 'self'" || page.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("task page: %d %v", page.Code, page.Header())
	}
	for _, name := range []string{"", "g/", "/t", "a/b/c"} {
		if _, err := taskReference(name); err == nil {
			t.Fatalf("name %q should be rejected", name)
		}
		missing := consoleStatus(t, h, "GET", "/task/"+name, "")
		if missing.Code != http.StatusNotFound {
			t.Fatalf("rejected %q: %d", name, missing.Code)
		}
	}
	for _, path := range []string{"/task/g", "/task/g/t/x"} {
		missing := consoleStatus(t, h, "GET", path, "")
		if missing.Code != http.StatusNotFound {
			t.Fatalf("%s: %d", path, missing.Code)
		}
	}
	post := consoleStatus(t, h, "POST", "/task/g/t", "")
	if post.Code != http.StatusMethodNotAllowed || post.Header().Get("Allow") != "GET" {
		t.Fatalf("post task: %d %v", post.Code, post.Header())
	}
	answer := consoleStatus(t, h, "GET", "/task/answer", "")
	if answer.Code != http.StatusMethodNotAllowed || answer.Header().Get("Allow") != "POST" {
		t.Fatalf("answer: %d %v", answer.Code, answer.Header())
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
