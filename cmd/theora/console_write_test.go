package main

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

func consolePost(h http.Handler, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", "http://localhost:1234"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	out := httptest.NewRecorder()
	h.ServeHTTP(out, req)
	return out
}

func writeConsole(t *testing.T) (string, *store.Store, *consoleControl, http.Handler) {
	dir, s := projectStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	signals := newConsoleSignals()
	c := newConsoleControl(ctx, dir, "127.0.0.1:1", signals)
	return dir, s, c, uiHandlerControl(s, dir, "127.0.0.1:1234", c.wake, signals, c)
}

func quotaListener(t *testing.T) (string, <-chan struct{}) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	accepted := make(chan struct{}, 16)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			conn.Close()
			accepted <- struct{}{}
		}
	}()
	return listener.Addr().String(), accepted
}

func awaitSignal(t *testing.T, ch <-chan struct{}) {
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatal("signal timeout")
	}
}

func TestConsoleEngineStartStop(t *testing.T) {
	t.Parallel()
	dir, _, c, h := writeConsole(t)
	c.wake, _ = quotaListener(t)
	waited := make(chan struct{})
	c.executable = func() (string, error) { return "current.exe", nil }
	calls := 0
	c.start = func(binary, command, project, log string) (int, func() error, error) {
		calls++
		if binary != "current.exe" || command != "run" || project != dir || log != "run.log" {
			t.Errorf("launch: %s %s %s %s", binary, command, project, log)
		}
		return os.Getpid(), func() error { <-waited; return nil }, nil
	}
	defer close(waited)
	if r := consolePost(h, "/engine/start", `{}`); r.Code != 200 {
		t.Fatal(r.Code, r.Body)
	}
	if r := consolePost(h, "/engine/start", `{}`); r.Code != 409 || calls != 1 {
		t.Fatal(r.Code, calls)
	}
	if r := consolePost(h, "/engine/stop", `{}`); r.Code != 200 {
		t.Fatal(r.Code, r.Body)
	}
	if _, err := os.Stat(runtimePath(dir, "stop")); err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	c.enginePID = 0
	c.mu.Unlock()
	if err := writeParentState(dir, parentState{PID: os.Getpid()}); err != nil {
		t.Fatal(err)
	}
	state, err := consoleEngine(context.Background(), dir)
	if err != nil || state["state"] != "running" || state["restarting"] != true {
		t.Fatal(state, err)
	}
	if r := consolePost(h, "/engine/start", `{}`); r.Code != 409 {
		t.Fatal(r.Code)
	}
	if r := consolePost(h, "/engine/stop", `{}`); r.Code != 200 {
		t.Fatal(r.Code)
	}
}

func TestConsoleQuotaRefreshNeedsEngine(t *testing.T) {
	t.Parallel()
	dir, _, c, h := writeConsole(t)
	address, accepted := quotaListener(t)
	c.wake = address
	if r := consolePost(h, "/quota/refresh", `{}`); r.Code != 409 {
		t.Fatal(r.Code, r.Body)
	}
	if _, err := os.Stat(runtimePath(dir, "quota")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := writeParentState(dir, parentState{PID: os.Getpid()}); err != nil {
		t.Fatal(err)
	}
	if r := consolePost(h, "/quota/refresh", `{}`); r.Code != 200 {
		t.Fatal(r.Code, r.Body)
	}
	awaitSignal(t, accepted)
	if _, err := os.Stat(runtimePath(dir, "quota")); err != nil {
		t.Fatal(err)
	}
}

func TestConsoleRolesSaveAndConflict(t *testing.T) {
	t.Parallel()
	dir, _, _, h := writeConsole(t)
	settings, err := consoleSettings(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	roles := settings["roles"].(map[string][]config.Role)
	roles["implementer"][0].ServiceTier = "priority"
	roles["implementer"][0].ContextTokens = 400000
	roles["maestro"][0].Provider = "claude"
	roles["maestro"][0].ServiceTier = "default"
	body, _ := json.Marshal(consoleRow{"roles": roles, "revision": settings["revision"]})
	if r := consolePost(h, "/settings/roles", string(body)); r.Code != 200 {
		t.Fatal(r.Code, r.Body)
	}
	cfg, err := config.Load(filepath.Join(dir, ".theora", "config", "theora.json"))
	// The omitted Briefer tier inherits Maestro's explicit fast-off value.
	roles["briefer"][0].ServiceTier = "default"
	if err != nil || !reflect.DeepEqual(consoleRoleLists(cfg.Roles), roles) {
		t.Fatalf("saved %+v want %+v: %v", cfg.Roles, roles, err)
	}
	if r := consolePost(h, "/settings/roles", string(body)); r.Code != 409 {
		t.Fatal(r.Code, r.Body)
	}
}

func TestConsoleRolesSaveWakes(t *testing.T) {
	t.Parallel()
	dir, _, c, h := writeConsole(t)
	address, accepted := quotaListener(t)
	c.wake = address
	settings, err := consoleSettings(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	roles := settings["roles"].(map[string][]config.Role)
	roles["implementer"][0].ServiceTier = "priority"
	body, err := json.Marshal(consoleRow{"roles": roles, "revision": settings["revision"]})
	if err != nil {
		t.Fatal(err)
	}
	if r := consolePost(h, "/settings/roles", string(body)); r.Code != 200 {
		t.Fatal(r.Code, r.Body)
	}
	awaitSignal(t, accepted)
	if r := consolePost(h, "/settings/roles", string(body)); r.Code != 409 {
		t.Fatal(r.Code, r.Body)
	}
	if r := consolePost(h, "/settings/roles", `{}`); r.Code != 400 {
		t.Fatal(r.Code, r.Body)
	}
	if err := os.Remove(filepath.Join(dir, ".theora", "config", "theora.json")); err != nil {
		t.Fatal(err)
	}
	if r := consolePost(h, "/settings/roles", string(body)); r.Code != 500 {
		t.Fatal(r.Code, r.Body)
	}
	select {
	case <-accepted:
		t.Fatal("failed save woke engine")
	case <-time.After(100 * time.Millisecond):
	}
	asset := servedConsoleText(t, h, "/static/views.js")
	if !strings.Contains(asset, "저장하면 실행 중인 엔진이 다음 run부터 씁니다. 진행 중인 run은 원래 모델로 끝납니다.") {
		t.Fatal("settings explanation missing")
	}
}

func TestConsoleProviderConnectConflict(t *testing.T) {
	t.Parallel()
	dir, _, c, h := writeConsole(t)
	entered, release := make(chan struct{}), make(chan struct{})
	c.loginRun = func(ctx context.Context, name, project string, out io.Writer) error {
		if project != dir || name != "codex" {
			t.Errorf("login args %s %s", name, project)
		}
		_, err := io.WriteString(out, "http://example.invalid/authorize\n")
		close(entered)
		<-release
		return err
	}
	defer close(release)
	if r := consolePost(h, "/provider/connect", `{"provider":"codex"}`); r.Code != 200 || !strings.Contains(r.Body.String(), "authorize") {
		t.Fatal(r.Code, r.Body)
	}
	awaitSignal(t, entered)
	if r := consolePost(h, "/provider/connect", `{"provider":"xai"}`); r.Code != 409 {
		t.Fatal(r.Code, r.Body)
	}
}

func TestConsoleGoalAddMatchesCLI(t *testing.T) {
	t.Parallel()
	_, s, _, h := writeConsole(t)
	dir, cli := projectStore(t)
	body := `{"id":"new-goal","title":"Goal","spec":"spec","tasks":[{"id":"first","title":"First","spec":"work","touches":["core/"]},{"id":"second","title":"Second","spec":"work","deps":["first"]}]}`
	path := filepath.Join(dir, "goal.json")
	writeTestFile(t, path, body)
	if code, err := addGoal(context.Background(), cli, path, "127.0.0.1:1"); code != 0 || err != nil {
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

func TestConsoleWritesRejectForeignOrigin(t *testing.T) {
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
