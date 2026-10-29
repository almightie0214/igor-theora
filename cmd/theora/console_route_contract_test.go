package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestConsoleRouteContract(t *testing.T) {
	t.Run("feature declarations", checkRouteDeclarations)
	t.Run("catalog conflicts", checkRouteConflicts)
	t.Run("dynamic addresses", checkRouteAddresses)
	t.Run("usage representations", checkRouteUsage)
	t.Run("generation retry", checkRouteRetry)
	t.Run("sensitive reads", checkRouteSensitiveReads)
	t.Run("live settings", checkRouteSettings)
	t.Run("raw status and log", checkRouteRaw)
	t.Run("push policy order", func(t *testing.T) {
		testHome(t)
		project, s := projectStore(t)
		h := uiHandler(s, project, "127.0.0.1:1234", "")
		for _, path := range []string{"/api/push", "/api/notices"} {
			r := httptest.NewRequest("GET", "https://pc.tailnet.ts.net"+path, nil)
			r.Header.Set("Origin", "http://localhost:1234")
			r.Header.Set("Sec-Fetch-Site", "cross-site")
			out := httptest.NewRecorder()
			h.ServeHTTP(out, r)
			var row map[string]any
			if out.Code != 403 || json.Unmarshal(out.Body.Bytes(), &row) != nil || row["error"] != "허용되지 않은 출처입니다" {
				t.Fatalf("%s: %d %s", path, out.Code, out.Body)
			}
		}
	})
}

func routeHandler(t *testing.T, s *store.Store, project string, routes []consoleRoute) http.Handler {
	ctx := contractContext(t)
	signals := newConsoleSignals(ctx)
	control := newConsoleControl(ctx, project, "", signals)
	return uiHandlerRoutes(s, project, "127.0.0.1:1234", "", signals, control, routes)
}

func checkRouteDeclarations(t *testing.T) {
	home := projectHome(t)
	a, sa := projectStore(t)
	b, sb := projectStore(t)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b}})
	for _, s := range []*store.Store{sa, sb} {
		ref := seedTask(t, s)
		if s == sb {
			transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
			transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "merged"})
		}
	}
	observers, versions := routeVersions(t, a, b)
	routes := []consoleRoute{
		{path: "/contract/task", method: http.MethodGet, detail: true, fetchSite: true, errorReply: func(w http.ResponseWriter, _ *http.Request, message string, status int) {
			consoleJSON(w, consoleRow{"error": message}, nil, status)
		}, api: func(r *http.Request, s *store.Store, _ string) (any, error, int) {
			return consoleRouteResult(consoleTask(r.Context(), s, "g/t"))
		}},
		{path: "/contract/goal", method: http.MethodGet, detail: true, api: func(r *http.Request, s *store.Store, _ string) (any, error, int) {
			return consoleRouteResult(consoleGoal(r.Context(), s, "g"))
		}},
	}
	h := routeHandler(t, sa, a, consoleJoinRoutes(consoleRoutes(), routes))
	for i, source := range consoleProjectSources(a).Sources {
		for _, path := range []string{"/contract/task", "/contract/goal"} {
			out := consoleGetRequest(h, path+"?project="+source.ID)
			var row map[string]any
			designOK(t, json.Unmarshal(out.Body.Bytes(), &row))
			want := []string{"ready", "done"}[i]
			if path == "/contract/goal" {
				want = []string{"open", "done"}[i]
			}
			if out.Code != 200 || row["status"] != want || row["project"] != source.ID {
				t.Fatalf("%s source %s: %d %s", path, source.ID, out.Code, out.Body)
			}
		}
	}
	checkRouteGuards(t, h)
	for i, observer := range observers {
		version, err := observer.DataVersion(contractContext(t))
		designOK(t, err)
		if version != versions[i] {
			t.Fatal("GET or rejected request wrote to project", i, versions[i], version)
		}
	}
	if out := consoleGetRequest(uiHandler(sa, a, "127.0.0.1:1234", ""), "/contract/task"); out.Code != 404 {
		t.Fatal("test route entered the product catalog", out.Code)
	}
}

func routeVersions(t *testing.T, projects ...string) ([]*store.Store, []int64) {
	var observers []*store.Store
	var versions []int64
	for _, project := range projects {
		s, err := store.OpenReadOnly(filepath.Join(project, ".theora", "data", "core.sqlite3"))
		designOK(t, err)
		t.Cleanup(func() { _ = s.Close() })
		version, err := s.DataVersion(contractContext(t))
		designOK(t, err)
		observers, versions = append(observers, s), append(versions, version)
	}
	return observers, versions
}

func checkRouteGuards(t *testing.T, h http.Handler) {
	for _, tc := range []struct {
		method, path, host, header, value string
		code                              int
		body, allow                       string
	}{
		{"GET", "/contract/task", "foreign.test", "", "", 403, "forbidden host", ""},
		{"POST", "/contract/task", "", "Tailscale-Funnel-Request", "1", 403, "forbidden host", ""},
		{"POST", "/contract/task", "", "Origin", "https://foreign.test", 403, "forbidden origin", ""},
		{"POST", "/contract/task", "", "", "", 405, "GET only", "GET"},
		{"GET", "/contract/task", "", "Sec-Fetch-Site", "cross-site", 403, "forbidden fetch site", ""},
		{"GET", "/contract/task?project=unknown", "", "", "", 400, "", ""},
	} {
		r := httptest.NewRequest(tc.method, "http://localhost:1234"+tc.path, nil)
		if tc.host != "" {
			r.Host = tc.host
		}
		if tc.header != "" {
			r.Header.Set(tc.header, tc.value)
		}
		out := httptest.NewRecorder()
		h.ServeHTTP(out, r)
		if out.Code != tc.code || !strings.Contains(out.Body.String(), tc.body) || out.Header().Get("Allow") != tc.allow || !strings.HasPrefix(out.Header().Get("Content-Type"), "application/json") {
			t.Fatalf("%+v: %d %s %v", tc, out.Code, out.Body, out.Header())
		}
	}
}

func checkRouteConflicts(t *testing.T) {
	testHome(t)
	project, s := projectStore(t)
	calls := 0
	exact := consoleRoute{path: "/contract/shared", method: http.MethodGet, serve: func(w http.ResponseWriter, r *http.Request, _ consoleTarget, _ *consoleControl) {
		calls++
		_, _ = w.Write([]byte("called"))
	}}
	dynamic := exact
	dynamic.path, dynamic.match = "", func(path string) bool { return path == exact.path }
	invalid := exact
	invalid.path = "not/an/absolute/path"
	invalidMethod := exact
	invalidMethod.method = "GET, POST"
	for _, routes := range [][]consoleRoute{{exact, exact}, {exact, dynamic}, {dynamic, dynamic}, {invalid}, {invalidMethod}} {
		h := routeHandler(t, s, project, routes)
		if out := consoleGetRequest(h, exact.path); out.Code != 500 || calls != 0 {
			t.Fatal("conflicting owners executed", out.Code, calls)
		}
	}
	post := exact
	post.method = http.MethodPost
	h := routeHandler(t, s, project, []consoleRoute{post, exact})
	r := httptest.NewRequest(http.MethodPut, "http://localhost:1234"+exact.path, nil)
	out := httptest.NewRecorder()
	h.ServeHTTP(out, r)
	if out.Code != 405 || out.Header().Get("Allow") != "GET, POST" || calls != 0 {
		t.Fatal("different methods did not compose", out.Code, out.Header(), calls)
	}
	if out := consoleGetRequest(h, exact.path); out.Code != 200 || calls != 1 {
		t.Fatal("composed route did not execute once", out.Code, calls)
	}
}

func checkRouteAddresses(t *testing.T) {
	testHome(t)
	project, s := projectStore(t)
	seedTask(t, s)
	h := uiHandler(s, project, "127.0.0.1:1234", "")
	for _, tc := range []struct {
		method, path string
		code         int
		allow        string
	}{
		{"GET", "/task/g/!", 200, ""},
		{"GET", "/task/g/", 404, ""},
		{"GET", "/api/task/g/", 400, ""},
		{"GET", "/api/task/g/absent", 400, ""},
		{"GET", "/api/goal/absent", 404, ""},
		{"GET", "/api/goal/", 404, ""},
		{"GET", "/api/goal/g/extra", 404, ""},
		{"GET", "/usage/", 404, ""},
		{"GET", "/usage/goal/extra", 404, ""},
		{"POST", "/api/goal/g/extra", 405, "GET"},
		{"GET", "/api/design/0", 404, ""},
		{"GET", "/api/design/1/extra", 404, ""},
		{"GET", "/api/design/stream/1/extra", 404, ""},
		{"GET", "/api/design/attachment/1/extra", 404, ""},
		{"GET", "/design/1/extra", 404, ""},
		{"GET", "/api/compare/report/g/extra", 404, ""},
		{"GET", "/compare/report/g/extra", 404, ""},
		{"GET", "/api/log/g/t/extra", 404, ""},
		{"GET", "/log/g/t/extra", 404, ""},
		{"GET", "/status/g/extra", 404, ""},
		{"GET", "/api/settings/models/extra", 404, ""},
	} {
		r := httptest.NewRequest(tc.method, "http://localhost:1234"+tc.path, nil)
		out := httptest.NewRecorder()
		h.ServeHTTP(out, r)
		if out.Code != tc.code || out.Header().Get("Allow") != tc.allow {
			t.Fatalf("%s %s: %d %.200s %v", tc.method, tc.path, out.Code, out.Body.String(), out.Header())
		}
	}
}

func checkRouteRetry(t *testing.T) {
	home := projectHome(t)
	a, sa := projectStore(t)
	b, sb := projectStore(t)
	seedTask(t, sb)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b}})
	source := consoleProjectSources(a).Sources[1].ID
	for _, failures := range []int{1, 3} {
		var opened []*store.Store
		route := consoleRoute{path: "/contract/retry", method: http.MethodGet, detail: true, api: func(r *http.Request, s *store.Store, _ string) (any, error, int) {
			opened = append(opened, s)
			if len(opened) <= failures {
				return consoleRouteResult(nil, store.ErrExecutionGeneration)
			}
			return consoleRouteResult(consoleTask(r.Context(), s, "g/t"))
		}}
		out := consoleGetRequest(routeHandler(t, sa, a, []consoleRoute{route}), route.path+"?project="+source)
		want, calls := 200, 2
		if failures == 3 {
			want, calls = 409, 3
		}
		if out.Code != want || len(opened) != calls {
			t.Fatalf("generation failures %d: %d %s, calls %d", failures, out.Code, out.Body, len(opened))
		}
		for _, s := range opened {
			if _, err := s.Task(contractContext(t), graph.TaskRef{GoalID: "g", ID: "t"}); err == nil {
				t.Fatal("source Store remained open after attempt")
			}
		}
	}
}

func checkRouteSensitiveReads(t *testing.T) {
	testHome(t)
	project, s := projectStore(t)
	h := uiHandler(s, project, "127.0.0.1:1234", "")
	for _, path := range []string{"/api/assistant/avatar", "/api/design", "/api/design/1", "/api/design/stream/1", "/api/mcp", "/api/settings/models", "/api/notices"} {
		for _, site := range []string{"same-site", "cross-site"} {
			r := httptest.NewRequest("GET", "http://localhost:1234"+path, nil)
			r.Header.Set("Sec-Fetch-Site", site)
			out := httptest.NewRecorder()
			h.ServeHTTP(out, r)
			var row map[string]any
			if out.Code != 403 || json.Unmarshal(out.Body.Bytes(), &row) != nil || row["error"] == nil {
				t.Fatalf("%s %s: %d %s", path, site, out.Code, out.Body)
			}
		}
	}
}

func checkRouteSettings(t *testing.T) {
	testHome(t)
	_, _, c, h := writeConsole(t)
	c.loginError = &consoleLoginError{Provider: "codex", Message: "current control login state", At: compareAt(1)}
	out := consoleGetRequest(h, "/api/settings")
	var row map[string]any
	designOK(t, json.Unmarshal(out.Body.Bytes(), &row))
	login, ok := row["login_error"].(map[string]any)
	if out.Code != 200 || !ok || login["message"] != c.loginError.Message || login["provider"] != c.loginError.Provider {
		t.Fatalf("settings bypassed live control: %d %s", out.Code, out.Body)
	}
}

func checkRouteRaw(t *testing.T) {
	home := projectHome(t)
	a, sa := projectStore(t)
	b, sb := projectStore(t)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b}})
	ctx := contractContext(t)
	for i, s := range []*store.Store{sa, sb} {
		seedTask(t, s)
		run := seedRun(t, s, "implement", 1)
		designOK(t, s.AppendEvent(ctx, run, "note", []string{`{"text":"local log"}`, `{"text":"foreign log"}`}[i], compareAt(2)))
		designOK(t, s.FinishRun(ctx, run, "succeeded", "", "", store.Usage{}, compareAt(3)))
	}
	h := uiHandler(sa, a, "127.0.0.1:1234", "")
	for _, selector := range []string{"", "g"} {
		path, args := "/status", []string{}
		if selector != "" {
			path, args = path+"/"+selector, []string{selector}
		}
		var want bytes.Buffer
		designOK(t, statusOutput(ctx, sa, args, &want, a))
		out := consoleGetRequest(h, path)
		if out.Code != 200 || out.Body.String() != want.String() || out.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
			t.Fatalf("raw status %s: %d %s; want %s", path, out.Code, out.Body, &want)
		}
	}
	for i, s := range []*store.Store{sa, sb} {
		path := "/log/g/t"
		if i == 1 {
			path += "?project=" + consoleProjectSources(a).Sources[1].ID
		}
		var want bytes.Buffer
		_, err := logOutput(ctx, s, arguments{values: []string{"g/t"}}, &want)
		designOK(t, err)
		out := consoleGetRequest(h, path)
		if out.Code != 200 || out.Body.String() != want.String() || out.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
			t.Fatalf("raw log %s: %d %s; want %s", path, out.Code, out.Body, &want)
		}
	}
}

func checkRouteUsage(t *testing.T) {
	testHome(t)
	project, s := projectStore(t)
	seedTask(t, s)
	seedStatusFixGoal(t, s, "done")
	ctx := contractContext(t)
	first := seedRun(t, s, "implement", 1)
	designOK(t, s.FinishRun(ctx, first, "succeeded", "", "", store.Usage{Input: 11, Output: 3}, compareAt(3)))
	second, err := s.StartRun(ctx, store.Run{GoalID: "fix-7-1", TaskID: "fix", Attempt: 1, Round: 1, Stage: "implement", StartedAt: compareAt(2)})
	designOK(t, err)
	designOK(t, s.FinishRun(ctx, second, "succeeded", "", "", store.Usage{Input: 23, Output: 7}, compareAt(3)))
	h := uiHandler(s, project, "127.0.0.1:1234", "")
	for _, tc := range []struct {
		path, accept, media, vary string
		code                      int
		args                      []string
	}{
		{"/usage", "text/html", "text/html", "Accept", 200, nil},
		{"/usage", "text/plain", "text/plain", "Accept", 200, nil},
		{"/usage/g", "text/html", "text/plain", "", 200, []string{"g"}},
		{"/usage/invalid", "", "text/plain", "", 400, nil},
	} {
		r := httptest.NewRequest("GET", "http://localhost:1234"+tc.path, nil)
		r.Header.Set("Accept", tc.accept)
		out := httptest.NewRecorder()
		h.ServeHTTP(out, r)
		if out.Code != tc.code || !strings.HasPrefix(out.Header().Get("Content-Type"), tc.media) || out.Header().Get("Vary") != tc.vary || out.Body.Len() == 0 {
			t.Fatalf("%+v: %d %s %v", tc, out.Code, out.Body, out.Header())
		}
		if tc.code == 200 && tc.media == "text/plain" {
			var want bytes.Buffer
			designOK(t, usageOutput(ctx, s, tc.args, &want, project))
			if out.Body.String() != want.String() {
				t.Fatalf("raw usage %q: %s; want %s", tc.path, out.Body, want.String())
			}
		}
	}
	// These writes have not moved into the read catalog.
	r := httptest.NewRequest("POST", "http://localhost:1234/goal/close", strings.NewReader("goal=g&reason=closed"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	out := httptest.NewRecorder()
	h.ServeHTTP(out, r)
	task, err := s.Task(context.Background(), graph.TaskRef{GoalID: "g", ID: "t"})
	designOK(t, err)
	if out.Code != 200 || !strings.HasPrefix(task.BlockedReason, "closed: ") {
		t.Fatal("unconverted form write changed", out.Code, out.Body, task)
	}
}
