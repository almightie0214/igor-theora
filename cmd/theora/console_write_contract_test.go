package main

import (
	"context"
	"encoding/json"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func caseConsoleGoalAddMatchesCLI(t *testing.T) {
	t.Parallel()
	_, s, _, h := writeConsole(t)
	dir, cli := projectStore(t)
	body := `{"id":"new-goal","title":"Goal","spec":"spec","tasks":[{"id":"first","title":"First","spec":"work","touches":["core/"]},{"id":"second","title":"Second","spec":"work","touches":["cmd/"],"deps":["first"]}]}`
	path := filepath.Join(dir, "goal.json")
	writeTestFile(t, path, body)
	if code, err := addGoal(context.Background(), cli, path, dir, testIssues(), io.Discard, "127.0.0.1:1"); code != 0 || err != nil {
		t.Fatal(code, err)
	}
	if r := consolePost(h, "/goal/add", body); r.Code != 200 {
		t.Fatal(r.Code, r.Body)
	}
	got, _ := s.Tasks(context.Background(), "new-goal")
	want, _ := cli.Tasks(context.Background(), "new-goal")
	if !reflect.DeepEqual(got, want) {
		t.Fatal(got, want)
	}
	if r := consolePost(h, "/goal/add", body); r.Code != 409 {
		t.Fatal(r.Code, r.Body)
	}
	for _, bad := range []string{strings.Replace(body, `"new-goal"`, `"Bad"`, 1), strings.Replace(body, `["first"]`, `["missing"]`, 1), strings.Replace(body, `"title":"Goal"`, `"title":"Goal","unknown":true`, 1)} {
		if r := consolePost(h, "/goal/add", bad); r.Code != 400 {
			t.Fatal(r.Code, r.Body)
		}
	}
}

func caseConsoleRolesSaveAndConflict(t *testing.T) {
	t.Parallel()
	dir, _, _, h := writeConsole(t)
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	writeTestFile(t, path, `{"roles":{"maestro":{},"curator":{},"retro":{}}}`)
	settings, err := consoleSettings(dir)
	if err != nil || len(settings["roles"].(map[string][]config.Role)) != 6 {
		t.Fatal(settings, err)
	}
	roles := settings["roles"].(map[string][]config.Role)
	before := append([]config.Role{}, roles["implementer"]...)
	roles["implementer"][0].ServiceTier = "priority"
	roles["implementer"][0].ContextTokens = 400000
	body, _ := json.Marshal(consoleRow{"role": "implementer", "before": before, "entries": roles["implementer"]})
	out := consolePost(h, "/settings/roles", string(body))
	if out.Code != 200 {
		t.Fatal(out.Code, out.Body)
	}
	var response consoleRolesSnapshot
	cfg, err := config.Load(path)
	if json.Unmarshal(out.Body.Bytes(), &response) != nil || err != nil || !reflect.DeepEqual(cfg.Roles.Implementer.Entries(), roles["implementer"]) || !reflect.DeepEqual(response.Roles, consoleRoleLists(cfg.Roles)) || response.Revision == "" || response.Inherited["briefer"] != "maestro" || cfg.Roles.Curator.ContextTokens != 400000 || cfg.Roles.Retro.ServiceTier != "priority" {
		t.Fatalf("saved %+v response %+v: %v", cfg.Roles, response, err)
	}
	if r := consolePost(h, "/settings/roles", string(body)); r.Code != 409 {
		t.Fatal(r.Code, r.Body)
	}
}

func caseConsoleWritesRejectForeignOrigin(t *testing.T) {
	t.Parallel()
	_, _, _, h := writeConsole(t)
	paths := []string{"/settings/roles", "/provider/connect", "/provider/disconnect", "/provider/order", "/goal/add", "/quota/refresh", "/engine/start", "/engine/stop", "/ui/restart", "/ui/stop"}
	for _, path := range paths {
		req := httptest.NewRequest("POST", "http://localhost:1234"+path, strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://foreign.invalid")
		out := httptest.NewRecorder()
		h.ServeHTTP(out, req)
		if out.Code != 403 || !strings.Contains(out.Header().Get("Content-Type"), "application/json") || !strings.Contains(out.Body.String(), `"error"`) {
			t.Fatalf("%s: %d %s", path, out.Code, out.Body)
		}
		req = httptest.NewRequest("GET", "http://localhost:1234"+path, nil)
		out = httptest.NewRecorder()
		h.ServeHTTP(out, req)
		if path == "/settings/roles" {
			if out.Code != 200 || !strings.Contains(out.Header().Get("Content-Type"), "text/html") || !strings.Contains(out.Body.String(), "/static/console.js") {
				t.Fatalf("roles page: %d %s", out.Code, out.Body)
			}
		} else if out.Code != 405 || out.Header().Get("Allow") != "POST" {
			t.Fatalf("%s: %d", path, out.Code)
		}
	}
	for _, body := range []string{`{"unknown":1}`, `null`, `{} {}`, `{"x":"` + strings.Repeat("a", 65536) + `"}`} {
		if r := consolePost(h, "/ui/stop", body); r.Code != 400 {
			t.Fatal(r.Code, r.Body)
		}
	}
}

func caseSaveLimitsKeepsOtherKeys(t *testing.T) {
	t.Parallel()
	dir, _, c, h := limitsConsole(t)
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	original := `{"roles": {"implementer": {"model":"custom"}}, "limits": {"max_attempts": 7}, "tools": {"run_allow": [["go"]]}}`
	writeTestFile(t, path, original)
	wakes := 0
	c.wakeSettings = func(address string) {
		wakes++
		cfg, err := config.Load(path)
		if address != c.wake || err != nil || cfg.Limits.MaxParallelTasks != 4 {
			t.Error("wake before save", cfg, err)
		}
	}
	if r := consolePost(h, "/settings/limits", `{"max_parallel_tasks":4}`); r.Code != 200 {
		t.Fatal(r.Code, r.Body)
	}
	var before, after map[string]json.RawMessage
	_ = json.Unmarshal([]byte(original), &before)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &after); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"roles", "tools"} {
		if string(before[key]) != string(after[key]) {
			t.Fatal("raw key changed", key)
		}
	}
	cfg, err := config.Load(path)
	if err != nil || cfg.Limits.MaxAttempts != 7 || wakes != 1 {
		t.Fatal(cfg, wakes, err)
	}
	writeTestFile(t, path, `{"tools":{"run_timeout":"-1s"}}`)
	if r := consolePost(h, "/settings/limits", `{"max_parallel_tasks":2}`); r.Code != 500 {
		t.Fatal(r.Code, r.Body)
	}
	data, err = os.ReadFile(path)
	if err != nil || string(data) != `{"tools":{"run_timeout":"-1s"}}` {
		t.Fatal("failed validation published file", string(data), err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if r := consolePost(h, "/settings/limits", `{"max_parallel_tasks":2}`); r.Code != 500 {
		t.Fatal(r.Code, r.Body)
	}
	if wakes != 1 {
		t.Fatal("failed save woke engine", wakes)
	}
}

func awaitSignal(t *testing.T, ch <-chan struct{}) {
	select {
	case <-ch:
	case <-contractContext(t).Done():
		t.Fatal("signal timeout")
	}
}

func consolePost(h http.Handler, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", "http://localhost:1234"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	out := httptest.NewRecorder()
	h.ServeHTTP(out, req)
	return out
}

func limitsConsole(t *testing.T) (string, *store.Store, *consoleControl, http.Handler) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := config.Save(path, config.Default(dir, config.DefaultRoles(dir))); err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(filepath.Join(dir, "test.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	signals := newConsoleSignals()
	c := newConsoleControl(context.Background(), dir, "unused-test-address", signals)
	c.wakeSettings = func(string) { t.Error("unexpected wake") }
	return dir, s, c, uiHandlerControl(s, dir, "127.0.0.1:1234", c.wake, signals, c)
}

func quotaListener(t *testing.T) (string, <-chan struct{}) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(contractContext(t))
	done := make(chan struct{})
	t.Cleanup(func() { cancel(); listener.Close(); <-done })
	accepted := make(chan struct{}, 16)
	go func() {
		defer close(done)
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			conn.Close()
			select {
			case accepted <- struct{}{}:
			case <-ctx.Done():
				return
			}
		}
	}()
	return listener.Addr().String(), accepted
}

func writeConsole(t *testing.T) (string, *store.Store, *consoleControl, http.Handler) {
	dir, s := projectStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	signals := newConsoleSignals()
	c := newConsoleControl(ctx, dir, "127.0.0.1:1", signals)
	c.issues = testIssues()
	return dir, s, c, uiHandlerControl(s, dir, "127.0.0.1:1234", c.wake, signals, c)
}
