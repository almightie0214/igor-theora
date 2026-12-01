package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestConsoleRouteContract(t *testing.T) {
	t.Run("feature declarations", checkRouteDeclarations)
	t.Run("write declaration policies", checkRouteWritePolicies)
	t.Run("prepared form", checkRoutePreparedForm)
	t.Run("prepared large JSON", checkRoutePreparedJSON)
	t.Run("prepared binary and special bodies", checkRouteWriteBodies)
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
		r := httptest.NewRequest("GET", "https://pc.tailnet.ts.net/api/push", nil)
		r.Header.Set("Origin", "http://localhost:1234")
		r.Header.Set("Sec-Fetch-Site", "cross-site")
		out := httptest.NewRecorder()
		h.ServeHTTP(out, r)
		var row map[string]any
		if out.Code != 403 || json.Unmarshal(out.Body.Bytes(), &row) != nil || row["error"] != "허용되지 않은 출처입니다" {
			t.Fatalf("%d %s", out.Code, out.Body)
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
			return consoleRouteResult(consoleTask(r.Context(), s, "G-1/T-1"))
		}},
		{path: "/contract/goal", method: http.MethodGet, detail: true, api: func(r *http.Request, s *store.Store, _ string) (any, error, int) {
			return consoleRouteResult(consoleGoal(r.Context(), s, "G-1"))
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
		{"GET", "/task/G-1/T-1", 200, ""},
		{"GET", "/task/g/!", 404, ""},
		{"GET", "/task/g/", 404, ""},
		{"GET", "/api/task/g/", 400, ""},
		{"GET", "/api/task/g/absent", 400, ""},
		{"GET", "/api/goal/absent", 404, ""},
		{"GET", "/api/goal-tasks/absent", 404, ""},
		{"GET", "/api/goal-tasks/", 404, ""},
		{"GET", "/api/goal-tasks/G-1/extra", 404, ""},
		{"GET", "/api/goal-tasks/G-1?unknown=1", 400, ""},
		{"POST", "/api/goal-tasks/G-1", 405, "GET"},
		{"GET", "/api/retro-card/", 404, ""},
		{"GET", "/api/retro-card/R7.1/extra", 404, ""},
		{"GET", "/api/retro-card/R7.1?unknown=1", 400, ""},
		{"GET", "/api/retro-card/R7.1?project=unknown", 400, ""},
		{"GET", "/api/retro-card/R7.1?project=x&project=x", 400, ""},
		{"GET", "/api/retro-card/R7.1?project=%ZZ", 400, ""},
		{"POST", "/api/retro-card/R7.1", 405, "GET"},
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
			return consoleRouteResult(consoleTask(r.Context(), s, "G-1/T-1"))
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
			if _, err := s.Task(contractContext(t), graph.TaskRef{GoalID: "G-1", ID: "T-1"}); err == nil {
				t.Fatal("source Store remained open after attempt")
			}
		}
	}
}

func checkRouteSensitiveReads(t *testing.T) {
	testHome(t)
	project, s := projectStore(t)
	h := uiHandler(s, project, "127.0.0.1:1234", "")
	for _, path := range []string{"/api/assistant/avatar", "/api/design", "/api/design/1", "/api/design/stream/1", "/api/mcp", "/api/settings/models", "/api/retro-card/R7.1"} {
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
		designOK(t, s.FinishRun(ctx, run, "succeeded", "", "", compareAt(3)))
	}
	h := uiHandler(sa, a, "127.0.0.1:1234", "")
	for _, selector := range []string{"", "G-1"} {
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
		path := "/log/G-1/T-1"
		if i == 1 {
			path += "?project=" + consoleProjectSources(a).Sources[1].ID
		}
		var want bytes.Buffer
		_, err := logOutput(ctx, s, arguments{values: []string{"G-1/T-1"}}, &want)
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
	appendUsageRow(t, s, first, compareAt(3), store.Usage{Input: 11, Output: 3})
	designOK(t, s.FinishRun(ctx, first, "succeeded", "", "", compareAt(3)))
	second, err := s.StartRun(ctx, store.Run{GoalID: "G-2", TaskID: "T-2", Attempt: 1, Round: 1, Stage: "implement", StartedAt: compareAt(2)})
	designOK(t, err)
	appendUsageRow(t, s, second, compareAt(3), store.Usage{Input: 23, Output: 7})
	designOK(t, s.FinishRun(ctx, second, "succeeded", "", "", compareAt(3)))
	h := uiHandler(s, project, "127.0.0.1:1234", "")
	for _, tc := range []struct {
		path, accept, media, vary, encoding string
		code                                int
		args                                []string
	}{
		{"/usage", "text/html", "text/html", "Accept", "", 200, nil},
		{"/usage", "text/plain", "text/plain", "Accept", "", 200, nil},
		{"/usage/G-1", "text/html", "text/plain", "", "", 200, []string{"G-1"}},
		{"/usage/invalid", "", "text/plain", "", "", 400, nil},
		{"/usage", "text/html", "text/html", "Accept", "gzip", 200, nil},
		{"/usage", "text/plain", "text/plain", "Accept", "gzip", 200, nil},
		{"/usage/G-1", "text/html", "text/plain", "", "gzip", 200, []string{"G-1"}},
		{"/usage/invalid", "", "text/plain", "", "gzip", 400, nil},
	} {
		r := httptest.NewRequest("GET", "http://localhost:1234"+tc.path, nil)
		r.Header.Set("Accept", tc.accept)
		r.Header.Set("Accept-Encoding", tc.encoding)
		out := httptest.NewRecorder()
		h.ServeHTTP(out, r)
		checkRouteUsageVary(t, out.Header(), tc.vary)
		body := out.Body.Bytes()
		if out.Header().Get("Content-Encoding") != tc.encoding {
			t.Fatal("usage encoding", tc, out.Header())
		}
		if tc.encoding == "gzip" {
			reader, err := gzip.NewReader(bytes.NewReader(body))
			designOK(t, err)
			body, err = io.ReadAll(reader)
			designOK(t, err)
			designOK(t, reader.Close())
		}
		if out.Code != tc.code || !strings.HasPrefix(out.Header().Get("Content-Type"), tc.media) || len(body) == 0 {
			t.Fatalf("%+v: %d %s %v", tc, out.Code, out.Body, out.Header())
		}
		if tc.code == 200 && tc.media == "text/plain" {
			var want bytes.Buffer
			designOK(t, usageOutput(ctx, s, tc.args, &want, project))
			if string(body) != want.String() {
				t.Fatalf("raw usage %q: %s; want %s", tc.path, body, want.String())
			}
		}
	}
}

func checkRouteUsageVary(t *testing.T, header http.Header, routeVary string) {
	t.Helper()
	got := map[string]bool{}
	for _, value := range header.Values("Vary") {
		for _, token := range strings.Split(value, ",") {
			got[strings.ToLower(strings.TrimSpace(token))] = true
		}
	}
	want := map[string]bool{"accept-encoding": true}
	if routeVary != "" {
		want[strings.ToLower(routeVary)] = true
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatal("usage negotiation Vary", header.Values("Vary"), "want", want)
	}
}

func checkRouteWritePolicies(t *testing.T) {
	home := projectHome(t)
	a, sa := projectStore(t)
	b, sb := projectStore(t)
	seedTask(t, sb)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b}})
	foreign := consoleProjectSources(a).Sources[1].ID
	writeTestFile(t, settingsPath(), `{"limits":{"max_parallel_tasks":8}}`)
	designOK(t, consoleInboxWrite(a, []string{"local"}))
	designOK(t, consoleInboxWrite(b, []string{"prior"}))
	signals := newConsoleSignals(contractContext(t))
	c := newConsoleControl(contractContext(t), a, "", signals)
	wakes, calls := 0, []int{0, 0}
	c.wakeEngine = func(project, _ string) {
		wakes++
		if project != a {
			t.Errorf("shared settings woke %s, want %s", project, a)
		}
	}
	features := []consoleRoute{consoleLimitsWriteRoutes()[0], consoleInboxWriteRoutes()[0]}
	var opened *store.Store
	for i := range features {
		serve := features[i].serve
		features[i].path = []string{"/contract/limits", "/contract/dismiss"}[i]
		features[i].serve = func(w http.ResponseWriter, r *http.Request, target consoleTarget, c *consoleControl) {
			calls[i]++
			if i == 1 {
				opened = target.Store
			}
			serve(w, r, target, c)
		}
	}
	h := uiHandlerRoutes(sa, a, "127.0.0.1:1234", "", signals, c, consoleJoinRoutes(consoleRoutes(), features))
	out := consolePost(h, features[0].path, `{"max_parallel_tasks":7,"max_parallel_tasks":12,"max_parallel_tasks":null,"compaction_percent":80,"run_idle_timeout":"30m","human_wait":"20m"}`)
	var saved struct {
		Limits struct {
			MaxParallelTasks int `json:"max_parallel_tasks"`
		}
	}
	designOK(t, json.Unmarshal([]byte(readFileString(t, settingsPath())), &saved))
	if out.Code != 200 || out.Body.String() != "{\"compaction_percent\":80,\"human_wait\":\"20m\",\"max_parallel_tasks\":12,\"run_idle_timeout\":\"30m\"}\n" || wakes != 1 || calls[0] != 1 || saved.Limits.MaxParallelTasks != 12 {
		t.Fatal("shared JSON declaration", out.Code, out.Body, wakes, calls, saved)
	}
	out = consolePost(h, features[1].path+"?project="+foreign, `{"keys":null,"keys":["foreign"]}`)
	keys, err := consoleInboxRead(b)
	designOK(t, err)
	local, err := consoleInboxRead(a)
	designOK(t, err)
	if out.Code != 200 || !reflect.DeepEqual(keys, []string{"prior", "foreign"}) || !reflect.DeepEqual(local, []string{"local"}) || calls[1] != 1 {
		t.Fatal("project JSON declaration", out.Code, out.Body, keys, local, calls)
	}
	if opened == nil || opened == sa || opened == sb {
		t.Fatal("foreign source did not own its Store")
	}
	if _, err := opened.Task(contractContext(t), graph.TaskRef{GoalID: "G-1", ID: "T-1"}); err == nil {
		t.Fatal("write source Store remained open after the HTTP response")
	}
	checkRouteWriteGuards(t, h, a, b, foreign, &wakes)
	t.Run("unregistered writes", func(t *testing.T) {
		product := uiHandler(sa, a, "127.0.0.1:1234", "")
		for _, route := range features {
			if out := consoleGetRequest(product, route.path); out.Code != 404 {
				t.Fatal("test route entered the product catalog", out.Code)
			}
			if out := consolePost(product, route.path, `{}`); out.Code != 405 || out.Header().Get("Allow") != "GET" {
				t.Fatal("unknown POST changed", out.Code, out.Header())
			}
		}
	})
}

func checkRouteWriteGuards(t *testing.T, h http.Handler, a, b, foreign string, wakes *int) {
	files := []string{settingsPath(), consoleInboxPath(a), consoleInboxPath(b)}
	before := []string{readFileString(t, files[0]), readFileString(t, files[1]), readFileString(t, files[2])}
	observers, _ := routeVersions(t, a, b)
	var tasks [][]graph.Task
	for _, observer := range observers {
		rows, err := observer.Tasks(contractContext(t), "")
		designOK(t, err)
		tasks = append(tasks, rows)
	}
	for _, tc := range []struct {
		path, method, host, header, value, body, message, allow string
		code                                                    int
	}{
		{"/contract/limits", "POST", "foreign.test", "Origin", "https://foreign.test", `{"max_parallel_tasks":20}`, "forbidden host", "", 403},
		{"/contract/limits", "POST", "", "Tailscale-Funnel-Request", "1", `{"max_parallel_tasks":20}`, "forbidden host", "", 403},
		{"/contract/limits?project=unknown", "POST", "", "Origin", "https://foreign.test", `{"max_parallel_tasks":20}`, "forbidden origin", "", 403},
		{"/contract/limits?project=unknown", "PUT", "", "", "", `{"max_parallel_tasks":20}`, "POST only", "POST", 405},
		{"/contract/limits", "GET", "", "", "", `{"max_parallel_tasks":20}`, "POST only", "POST", 405},
		{"/contract/limits", "POST", "", "Sec-Fetch-Site", "cross-site", `{"max_parallel_tasks":20}`, "forbidden fetch site", "", 403},
		{"/contract/limits?project=" + foreign, "POST", "", "", "", `{"max_parallel_tasks":20}`, "not a write target", "", 400},
		{"/contract/dismiss?project=" + foreign + "&project=" + foreign, "POST", "", "", "", `{"keys":["changed"]}`, "project must occur once", "", 400},
		{"/contract/dismiss?project=unknown", "POST", "", "", "", `{"keys":["changed"]}`, "", "", 400},
		{"/contract/dismiss?project=%ZZ", "POST", "", "", "", `{"keys":["changed"]}`, "", "", 400},
		{"/contract/dismiss?project=" + foreign + "&extra=1", "POST", "", "", "", `{"keys":["changed"]}`, "unexpected write query parameter", "", 400},
		{"/contract/limits", "POST", "", "", "", strings.Repeat(" ", 64*1024) + `{"max_parallel_tasks":20}`, "exceeds", "", 400},
		{"/contract/limits", "POST", "", "", "", `{"max_parallel_tasks":0}`, "max_parallel_tasks", "", 400},
		{"/contract/dismiss?project=" + foreign, "POST", "", "", "", `{"keys":[]}`, "keys required", "", 400},
		{"/contract/dismiss?project=" + foreign, "POST", "", "", "", `{"keys":["changed"],"extra":1}`, "unknown field", "", 400},
	} {
		r := httptest.NewRequest(tc.method, "http://localhost:1234"+tc.path, strings.NewReader(tc.body))
		r.Header.Set("Content-Type", "application/json")
		if tc.host != "" {
			r.Host = tc.host
		}
		if tc.header != "" {
			r.Header.Set(tc.header, tc.value)
		}
		out := httptest.NewRecorder()
		h.ServeHTTP(out, r)
		if out.Code != tc.code || !strings.Contains(out.Body.String(), tc.message) || out.Header().Get("Allow") != tc.allow || !strings.HasPrefix(out.Header().Get("Content-Type"), "application/json") {
			t.Fatalf("%+v: %d %s %v", tc, out.Code, out.Body, out.Header())
		}
		for i, path := range files {
			if readFileString(t, path) != before[i] || *wakes != 1 {
				t.Fatal("rejected POST changed saved state", tc.path, path, *wakes)
			}
		}
		for i, observer := range observers {
			rows, err := observer.Tasks(contractContext(t), "")
			designOK(t, err)
			if !reflect.DeepEqual(rows, tasks[i]) {
				t.Fatal("rejected POST changed project tasks", tc.path, i, rows, tasks[i])
			}
		}
	}
}

func runDeclaredWrite(t *testing.T, c *consoleControl, target consoleTarget, path, media, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "http://localhost:1234"+path, strings.NewReader(body))
	r.Header.Set("Content-Type", media)
	out := httptest.NewRecorder()
	uiHandlerRoutes(target.Store, target.Path, "127.0.0.1:1234", target.Wake, c.signals, c, consoleRoutes()).ServeHTTP(out, r)
	return out
}

func checkRoutePreparedForm(t *testing.T) {
	testHome(t)
	project, s, c, _ := writeConsole(t)
	ref := seedTask(t, s)
	before, err := s.Task(contractContext(t), ref)
	designOK(t, err)
	target := consoleTarget{Path: project, Store: s, Home: project}
	wakes := 0
	c.wakeEngine = func(string, string) { wakes++ }
	for _, body := range []string{"goal=G-1&reason=closed&reason=again", "goal=G-1&reason=closed&extra=x"} {
		out := runDeclaredWrite(t, c, target, "/goal/close", "application/x-www-form-urlencoded", body)
		task, err := s.Task(contractContext(t), ref)
		designOK(t, err)
		if out.Code != 400 || !reflect.DeepEqual(task, before) || wakes != 0 {
			t.Fatal(out.Code, out.Body, task, wakes)
		}
	}
	out := runDeclaredWrite(t, c, target, "/goal/close", "application/x-www-form-urlencoded", "goal=G-1&reason=closed")
	task, err := s.Task(contractContext(t), ref)
	designOK(t, err)
	if out.Code != 200 || !strings.HasPrefix(task.BlockedReason, "closed: ") || wakes != 1 || !strings.HasPrefix(out.Header().Get("Content-Type"), "text/plain") {
		t.Fatal(out.Code, out.Body, task, wakes)
	}
}

func checkRoutePreparedJSON(t *testing.T) {
	testHome(t)
	project, s, c, h := writeConsole(t)
	target := consoleTarget{Path: project, Store: s, Home: project}
	wakes := 0
	c.wakeEngine = func(string, string) { wakes++ }
	// Padding crosses the ordinary JSON ceiling without exceeding the text domain.
	body := strings.Repeat(" ", 64*1024) + `{"chat":0,"text":"declared send"}`
	out := runDeclaredWrite(t, c, target, "/design/send", "application/json", body)
	var ids struct{ Chat, Turn int64 }
	designOK(t, json.Unmarshal(out.Body.Bytes(), &ids))
	_, turns, err := s.DesignChat(contractContext(t), ids.Chat)
	designOK(t, err)
	if out.Code != 200 || ids.Turn == 0 || len(turns) != 1 || turns[0].Text != "declared send" || wakes != 1 {
		t.Fatal(out.Code, out.Body, turns, wakes)
	}
	out = runDeclaredWrite(t, c, target, "/design/send", "application/json", strings.Repeat(" ", 16*1024*1024)+`{}`)
	_, after, err := s.DesignChat(contractContext(t), ids.Chat)
	designOK(t, err)
	if out.Code != 400 || !strings.Contains(out.Body.String(), "exceeds") || wakes != 1 || !reflect.DeepEqual(after, turns) {
		t.Fatal(out.Code, out.Body, wakes, after)
	}
	// A queued follow-up must reach the same chat through the public POST entry.
	out = consolePost(h, "/design/send", fmt.Sprintf(`{"chat":%d,"text":"second","mode":"queue","request_id":"original-entry"}`, ids.Chat))
	_, turns, err = s.DesignChat(contractContext(t), ids.Chat)
	designOK(t, err)
	if out.Code != 200 || len(turns) != 2 || turns[1].Text != "second" || wakes != 2 {
		t.Fatal(out.Code, out.Body, turns, wakes)
	}
}

func checkRouteWriteBodies(t *testing.T) {
	testHome(t)
	project, s, c, _ := writeConsole(t)
	target := consoleTarget{Path: project, Store: s, Home: project}
	wakes := 0
	c.wakeEngine = func(string, string) { wakes++ }
	c.labelLow = func(string) error { return nil }
	c.unlabelLow = func(string) error { return nil }
	png := designImage(t)
	data := append(png, make([]byte, 1024*1024-len(png))...)
	out := runDeclaredWrite(t, c, target, "/settings/assistant/avatar", "image/png", string(data))
	file := filepath.Join(project, ".theora", "data", "assistant-avatar")
	saved, err := os.ReadFile(file)
	designOK(t, err)
	if out.Code != 200 || !bytes.Equal(data, saved) {
		t.Fatal(out.Code, out.Body, len(saved))
	}
	out = runDeclaredWrite(t, c, target, "/settings/assistant/avatar", "image/png", string(data)+"x")
	after, err := os.ReadFile(file)
	designOK(t, err)
	if out.Code != 400 || !bytes.Equal(after, saved) {
		t.Fatal("oversize avatar changed file", out.Code)
	}
	out = runDeclaredWrite(t, c, target, "/settings/language", "application/json", strings.Repeat(" ", 64*1024)+`{"language":"en"}`)
	if out.Code != 400 || wakes != 0 {
		t.Fatal(out.Code, out.Body, wakes)
	}
	before, err := s.ExecutionControl(contractContext(t))
	designOK(t, err)
	out = runDeclaredWrite(t, c, target, "/execution", "application/json", `{"project":"p","scope":"project","action":"start","target":"","expected_generation":0,"expected_generation":0}`)
	afterControl, err := s.ExecutionControl(contractContext(t))
	designOK(t, err)
	if out.Code != 400 || !strings.Contains(out.Body.String(), "duplicate execution field") || before != afterControl {
		t.Fatal(out.Code, out.Body, before, afterControl)
	}
	r := httptest.NewRequest("POST", "https://pc.tailnet.ts.net/settings/push/subscribe", strings.NewReader(`{"endpoint":"https://fcm.googleapis.com/push"}`))
	r.Header.Set("Origin", "http://localhost:1234")
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	out = httptest.NewRecorder()
	uiHandlerRoutes(s, project, "127.0.0.1:1234", "", c.signals, c, consoleRoutes()).ServeHTTP(out, r)
	var row map[string]any
	designOK(t, json.Unmarshal(out.Body.Bytes(), &row))
	if out.Code != 403 || row["error"] != "허용되지 않은 출처입니다" || c.push != nil {
		t.Fatal(out.Code, row, c.push)
	}
}
