package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/almightie0214/igor-theora/core/store"
)

func TestConsoleTaskAddress(t *testing.T) {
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

func TestUIUsageAcceptsHTML(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	seedTask(t, s)
	h := uiHandler(s, dir, "127.0.0.1:1234", "127.0.0.1:1")
	index := consoleIndex(t, dir)
	checkUsageHTML(t, h, index)
	checkUsageText(t, h, s)
	checkUsageGoalText(t, h, s)
	view := consoleStatus(t, h, "GET", "/usage-view", "")
	if view.Code != 200 || view.Body.String() != index {
		t.Fatalf("usage-view: %d", view.Code)
	}
}

func checkUsageHTML(t *testing.T, h http.Handler, index string) {
	html := consoleStatus(t, h, "GET", "/usage", "text/html,application/xhtml+xml")
	if html.Code != 200 || html.Body.String() != index || html.Header().Get("Vary") != "Accept" {
		t.Fatalf("html usage: %d vary=%q", html.Code, html.Header().Get("Vary"))
	}
}

func checkUsageText(t *testing.T, h http.Handler, s *store.Store) {
	var want bytes.Buffer
	if err := usageOutput(context.Background(), s, nil, &want, ""); err != nil {
		t.Fatal(err)
	}
	for _, accept := range []string{"", "*/*"} {
		text := consoleStatus(t, h, "GET", "/usage", accept)
		if text.Code != 200 || text.Body.String() != want.String() || text.Header().Get("Vary") != "Accept" || text.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
			t.Fatalf("accept %q: %d %q vary=%q type=%q", accept, text.Code, text.Body.String(), text.Header().Get("Vary"), text.Header().Get("Content-Type"))
		}
	}
}

func checkUsageGoalText(t *testing.T, h http.Handler, s *store.Store) {
	var goal bytes.Buffer
	if err := usageOutput(context.Background(), s, []string{"g"}, &goal, ""); err != nil {
		t.Fatal(err)
	}
	scoped := consoleStatus(t, h, "GET", "/usage/g", "text/html,application/xhtml+xml")
	if scoped.Code != 200 || scoped.Body.String() != goal.String() || scoped.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Fatalf("goal usage: %d %q type=%q", scoped.Code, scoped.Body.String(), scoped.Header().Get("Content-Type"))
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
