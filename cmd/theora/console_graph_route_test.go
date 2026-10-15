package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Geometry assertions live in console_graph_test.mjs and consume the same
// modules as the UI. These Go checks cover HTTP delivery and SVG/CSS contracts.
func TestConsoleGraphRouteAsset(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	h := uiHandler(s, dir, "127.0.0.1:1234", "127.0.0.1:1")
	r := httptest.NewRecorder()
	h.ServeHTTP(r, httptest.NewRequest(http.MethodGet, "http://localhost:1234/static/graph.js", nil))
	if r.Code != http.StatusOK || r.Header().Get("Content-Type") != "text/javascript; charset=utf-8" {
		t.Fatalf("graph asset: status=%d MIME=%q body=%s", r.Code, r.Header().Get("Content-Type"), r.Body.String())
	}
	if r.Body.String() != mustConsoleAsset(t, "graph.js") {
		t.Fatal("HTTP graph asset differs from embedded module")
	}
	if !uiKnownPath("/static/graph.js") {
		t.Fatal("graph module is not a known UI path")
	}
	requireConsoleText(t, mustConsoleAsset(t, "views.js"), "import {graphLayout,graphRoutes} from './graph.js'")
	r = httptest.NewRecorder()
	h.ServeHTTP(r, httptest.NewRequest(http.MethodGet, "http://localhost:1234/static/console_graph_test.mjs", nil))
	if r.Code != http.StatusNotFound {
		t.Fatalf("fixture must not be publicly served: %d", r.Code)
	}
}

func TestConsoleGraphRouteMarkup(t *testing.T) {
	t.Parallel()
	views := mustConsoleAsset(t, "views.js")
	graph := consoleTextSection(t, views, "export function boardGraph(", "export function eventChip(")
	requireConsoleText(t, graph, `refX="8" refY="4" orient="auto"`, `markerUnits="userSpaceOnUse"`, `d="M 0 0 L 8 4 L 0 8 Z"`, `id="graph-arrow-${tone}"`, `url(#graph-arrow-${e.tone})`, "e.cross?' cross':''", "e.done?' done':''", "${e.tail}")
	css := mustConsoleAsset(t, "console.css")
	requireConsoleText(t, css, ".graph-edge.done{stroke:var(--done)}", ".graph-arrow.done{fill:var(--done)}", ".graph-edge.tip{stroke-dasharray:none}")
	if strings.Contains(css, "border-left-color:") || strings.Contains(graph, "refX=\"7\"") {
		t.Fatal("obsolete one-sided card border or detached arrow reference")
	}
}
