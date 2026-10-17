package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestConsoleApproveRun(t *testing.T) {
	for _, scenario := range []string{"approve", "deny", "expired"} {
		t.Run(scenario, func(t *testing.T) {
			_, s, _, h := writeConsole(t)
			ref, _ := telegramAsked(t, s)
			request := newRunRequest(t, s, ref, []string{"go", "env", "GOOS"}, "host check")
			for _, body := range []string{`{}`, `{"goal":"g","task":"t","seq":1}`, `{"goal":"g","task":"t","seq":1,"approve":null}`, `{"goal":"g","task":"t","seq":-1,"approve":true}`, `{"goal":"g","task":"t","seq":1,"approve":true,"extra":1}`} {
				if out := consolePost(h, "/task/approve_run", body); out.Code != 400 {
					t.Fatal(out.Code, out.Body.String())
				}
			}
			want := 200
			if scenario == "expired" {
				if err := s.Retry(context.Background(), ref, "human"); err != nil {
					t.Fatal(err)
				}
				want = 410
			}
			body := fmt.Sprintf(`{"goal":"g","task":"t","seq":%d,"approve":%t}`, request.Seq, scenario != "deny")
			out := consolePost(h, "/task/approve_run", body)
			if out.Code != want {
				t.Fatal(out.Code, out.Body.String())
			}
			requests, err := s.RunRequests(context.Background(), ref)
			if err != nil || len(requests) != 1 {
				t.Fatal(requests, err)
			}
			if want == 410 {
				if requests[0].Approval != nil {
					t.Fatal("expired request decided")
				}
				return
			}
			if requests[0].Approval == nil || *requests[0].Approval != (scenario != "deny") {
				t.Fatal(requests)
			}
			if out := consolePost(h, "/task/approve_run", body); out.Code != 409 {
				t.Fatal(out.Code, out.Body.String())
			}
		})
	}
}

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
	c.issues = testIssues()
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
	case <-time.After(15 * time.Second):
		t.Fatal("signal timeout")
	}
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

func TestSaveLimitsKeepsOtherKeys(t *testing.T) {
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
	writeTestFile(t, path, `{"tools":{"unknown":true}}`)
	if r := consolePost(h, "/settings/limits", `{"max_parallel_tasks":2}`); r.Code != 500 {
		t.Fatal(r.Code, r.Body)
	}
	data, err = os.ReadFile(path)
	if err != nil || string(data) != `{"tools":{"unknown":true}}` {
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

func TestSettingsLimitsRejectsOutOfRange(t *testing.T) {
	t.Parallel()
	dir, _, c, h := limitsConsole(t)
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	c.wakeSettings = func(string) { t.Error("invalid input woke engine") }
	for _, body := range []string{`{}`, `{"max_parallel_tasks":null}`, `{"max_parallel_tasks":0}`, `{"max_parallel_tasks":-1}`, `{"max_parallel_tasks":17}`, `{"max_parallel_tasks":1.5}`, `{"max_parallel_tasks":"2"}`, `{"max_parallel_tasks":true}`, `{"max_parallel_tasks":2,"max_attempts":3}`, `{"max_parallel_tasks":2} {}`} {
		if r := consolePost(h, "/settings/limits", body); r.Code != 400 {
			t.Fatal(body, r.Code, r.Body)
		}
	}
	r := httptest.NewRequest("POST", "http://localhost:1234/settings/limits", strings.NewReader(`{"max_parallel_tasks":2}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	out := httptest.NewRecorder()
	h.ServeHTTP(out, r)
	if out.Code != 403 {
		t.Fatal(out.Code)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(before) != string(after) {
		t.Fatal("invalid request changed config", err)
	}
	asset := servedConsoleText(t, h, "/static/console.js")
	section := consoleTextSection(t, asset, "function settingsPayload(", "function validRoles(")
	requireConsoleSequence(t, section, "if(kind==='limits')return {max_parallel_tasks:Number($('max-parallel-tasks').value)}", "if(kind==='limits'&&!$('max-parallel-tasks').validity.valid)", "settingsError(kind,'병렬 수는 1~16 정수입니다.')", "return;}", "state.settings.limits={max_parallel_tasks:payload.max_parallel_tasks}")
	requireConsoleText(t, asset, "event.target.id==='max-parallel-tasks'", "autosave('limits')", "'/settings/'+kind")
}

func TestSettingsLimitsAppliesNextAdmission(t *testing.T) {
	// Keep real-Git attempt preparation out of the package's parallel test burst;
	// provider-entry signals must still arrive within the existing five seconds.
	dir, s, c, h := limitsConsole(t)
	gitTest(t, dir, "init", "-b", "main")
	writeTestFile(t, filepath.Join(dir, ".gitignore"), ".theora/\n*.sqlite3*\n")
	writeTestFile(t, filepath.Join(dir, "theora.gate.json"), `{"commands":[["go","test","./..."]]}`)
	gitTest(t, dir, "add", ".gitignore", "theora.gate.json")
	gitTest(t, dir, "-c", "user.name=Test", "-c", "user.email=test@local", "commit", "-m", "fixture")
	remote := t.TempDir()
	gitTest(t, remote, "init", "--bare")
	gitTest(t, dir, "remote", "add", "fixture", remote)
	gitTest(t, dir, "push", "-u", "fixture", "main")
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	if err := config.SaveLimits(path, 1); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	e, ticks, entered := limitsAdmissionEngine(t, ctx, dir, s, cfg)
	done := make(chan error, 1)
	go func() { done <- e.Run(ctx) }()
	defer func() {
		cancel()
		select {
		case err := <-done:
			if err != nil && !errors.Is(err, context.Canceled) {
				t.Error(err)
			}
		case <-time.After(10 * time.Second):
			t.Error("engine did not stop")
		}
	}()
	awaitSignal(t, ticks)
	awaitSignal(t, entered)
	c.wakeSettings = func(string) {} // Drive the wake explicitly to inspect the pre-admission boundary without network.
	limitsRunning(t, ctx, s, 1)
	for _, step := range []struct {
		body          string
		before, after int
	}{
		{`{"max_parallel_tasks":2}`, 1, 2},
		{`{"max_parallel_tasks":1}`, 2, 2},
		{`{"max_parallel_tasks":3}`, 2, 3},
	} {
		if r := consolePost(h, "/settings/limits", step.body); r.Code != 200 {
			t.Fatal(r.Code, r.Body)
		}
		limitsRunning(t, ctx, s, step.before)
		e.Wake()
		awaitSignal(t, ticks)
		limitsRunning(t, ctx, s, step.after)
		if step.after > step.before {
			awaitSignal(t, entered)
		}
	}
}

// limitsAdmissionEngine seeds independent tasks and blocks every provider request
// until cancellation, keeping admission observations independent of completion.
func limitsAdmissionEngine(t *testing.T, ctx context.Context, dir string, s *store.Store, cfg config.Config) (*engine.Engine, chan struct{}, chan struct{}) {
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(`{"id":"g","title":"goal","spec":"spec","tasks":[{"id":"t1","title":"one","spec":"spec","touches":["one.txt"]},{"id":"t2","title":"two","spec":"spec","touches":["two.txt"]},{"id":"t3","title":"three","spec":"spec","touches":["three.txt"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	goal.Issue = 9
	if err := s.AddGoal(ctx, goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
	repo, err := gitops.Open(ctx, dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	reader := newSettingsReader(cfg, logger, func(context.Context, string) (*codex.Client, error) { return nil, codex.ErrNotLoggedIn })
	initial, err := reader.reload(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ticks, entered := make(chan struct{}, 16), make(chan struct{}, 16)
	provider := tellScript(func(ctx context.Context, _ codex.Request) (codex.Response, error) {
		entered <- struct{}{}
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	e := engine.New(engine.Deps{Store: s, Git: engine.RepoGit{Repo: repo}, Provider: provider, Clock: wakeClock{}, Limits: initial.Limits, Roles: initial.Roles, RunAllow: initial.RunAllow, Reload: reader.reload, ProjectPath: dir, Branch: "main", RoleContractsDir: cfg.Project.RoleContracts, Logger: logger, Revision: func() string { return "" }, AfterTick: func() { ticks <- struct{}{} }})
	return e, ticks, entered
}

func limitsRunning(t *testing.T, ctx context.Context, s *store.Store, want int) {
	running, err := s.RunningTasks(ctx)
	if err != nil || len(running) != want {
		t.Fatalf("running = %d, want %d: %v", len(running), want, err)
	}
	// Lowering the limit cannot interrupt either running Task, nor admit the third.
	for i, id := range []string{"t1", "t2", "t3"} {
		task, err := s.Task(ctx, graph.TaskRef{GoalID: "g", ID: id})
		if err != nil {
			t.Fatal(err)
		}
		expected := graph.ReadyStatus
		if i < want {
			expected = graph.Running
		}
		if task.Status != expected {
			t.Fatal(id, task.Status, expected)
		}
	}
}

func TestConsoleEngineStartStop(t *testing.T) {
	t.Parallel()
	dir, _, c, h := writeConsole(t)
	c.wake, _ = quotaListener(t)
	waited := make(chan struct{})
	c.executable = func() (string, error) { return "current.exe", nil }
	calls := 0
	c.start = func(binary string, args []string, project, log string) (int, func() error, error) {
		command := args[0]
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
	roles["designer"][0].ServiceTier = "default"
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
