package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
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

type wakeClock struct{ clock }

func (wakeClock) Wait(ctx context.Context, _ time.Duration) error {
	<-ctx.Done() // only explicit wakeups drive these tests
	return ctx.Err()
}

func wakePortEngine(t *testing.T) (*wakePort, <-chan struct{}) {
	dir := gitProject(t)
	s, err := store.Open(filepath.Join(dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	repo, err := gitops.Open(context.Background(), dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	port, err := openWakePort("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	role := engine.Role{ContextTokens: 1000}
	cfg := config.Default(dir, config.DefaultRoles(dir))
	ticks := make(chan struct{}, 16)
	deps := engine.Deps{Store: s, Git: engine.RepoGit{Repo: repo}, Provider: tellScript(nil), Clock: wakeClock{},
		Limits: engineLimits(cfg), ProjectPath: dir, Branch: "main",
		Roles:     engine.Roles{Implementer: role, Reviewer: role, Maestro: role},
		AfterTick: func() { ticks <- struct{}{} }}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- serveChild(ctx, dir, deps, port, nil) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("child: %v", err)
			}
		case <-time.After(30 * time.Second):
			t.Error("Run did not stop")
		}
	})
	select {
	case <-ticks:
	case <-time.After(30 * time.Second):
		t.Fatal("initial tick missing")
	}
	return port, ticks
}

func TestWakePortTriggersTick(t *testing.T) {
	t.Parallel()
	port, ticks := wakePortEngine(t)
	address := port.listener.Addr().String()
	conn, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	awaitSignal(t, ticks)
	connectWake(address)
	awaitSignal(t, ticks)
}

func TestWakePortSendsNoTickByte(t *testing.T) {
	// Real-Git startup must finish before the package's parallel test burst.
	port, ticks := wakePortEngine(t)
	conn, err := net.Dial("tcp", port.listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	awaitSignal(t, ticks)
	connectWake(port.listener.Addr().String())
	awaitSignal(t, ticks)
	readNoTickByte(t, conn)
}

func readNoTickByte(t *testing.T, conn net.Conn) {
	if err := conn.SetReadDeadline(time.Now().Add(50 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	var data [1]byte
	n, err := conn.Read(data[:])
	var timeout net.Error
	if n != 0 || !errors.As(err, &timeout) || !timeout.Timeout() {
		t.Fatalf("tick sent bytes or closed connection: %q %v", data[:n], err)
	}
}

// Real command fixtures need a live wake endpoint rather than a periodic tick.
// Restore their original process markers when the in-process child stops; the
// listening stub stays available for commands between fixture children.
func comparisonWakePort(t *testing.T, project string, wake func()) func() {
	paths := []string{filepath.Join(project, ".theora", "data", "run.lock"), runtimePath(project, "execution.json")}
	prior := make([][]byte, len(paths))
	for i, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		prior[i] = data
	}
	port, err := openWakePort("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go port.serve(wake)
	t.Cleanup(port.close)
	writeTestFile(t, paths[0], fmt.Sprint(os.Getpid()))
	if _, err := publishExecutionEndpoint(project, port); err != nil {
		t.Fatal(err)
	}
	return func() {
		for i, path := range paths {
			if prior[i] == nil {
				if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
					t.Error(err)
				}
			} else if err := os.WriteFile(path, prior[i], 0600); err != nil {
				t.Error(err)
			}
		}
	}
}

func TestWakePortInUseRefusesRun(t *testing.T) {
	t.Parallel()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	_, number, _ := net.SplitHostPort(address)
	cfg := config.Default(t.TempDir(), "")
	code, err := runCommand(context.Background(), cfg, arguments{child: true, wakeAt: address}, io.Discard, io.Discard, nil)
	if code != 1 || err == nil || !strings.Contains(err.Error(), number+" 포트를 쓰는 프로세스를 종료하라") {
		t.Fatalf("busy port: exit %d, %v", code, err)
	}
	listener.Close()
	first := address
	var port *wakePort
	served, err := startOnTestPort(func() (string, error) {
		if first != "" {
			next := first
			first = ""
			return next, nil
		}
		return listenUITestPort()
	}, func(next string) error {
		opened, err := openWakePort(next)
		if err != nil {
			return err
		}
		port = opened
		return nil
	})
	if err != nil {
		t.Fatal("port was not reusable:", err)
	}
	go port.serve(func() {})
	port.close()
	port, err = openWakePort(served)
	if err != nil {
		t.Fatal("child shutdown did not free port:", err)
	}
	port.listener.Close()
	t.Run("parent exits instead of retrying", func(t *testing.T) {
		binary := buildChild(t, fmt.Sprintf("package main\nimport (\"os\"; \"fmt\")\nfunc main(){fmt.Fprintln(os.Stderr, %q); os.Exit(1)}", number+" 포트를 쓰는 프로세스를 종료하라"))
		var stderr bytes.Buffer
		opts := parentTestOptions(binary, io.Discard, &stderr)
		code, _ := runParent(context.Background(), cfg, []string{"run", "--child"}, opts)
		if code != 1 || len(opts.clock.(*parentClock).waits) != 0 {
			t.Fatalf("parent retried occupied port: %d %s", code, stderr.String())
		}
	})
}

func wakeWriteSetup(t *testing.T, command string) (string, *store.Store, []string) {
	dir, s := projectStore(t)
	if command == "goal add" {
		writeTestFile(t, filepath.Join(dir, "goal.json"), `{"id":"g","title":"goal","spec":"spec","tasks":[{"id":"t","title":"task","spec":"spec","touches":["t.txt"]}]}`)
		return dir, s, []string{"goal.json"}
	}
	ref := seedTask(t, s)
	run := seedRun(t, s, "implement", 1)
	switch command {
	case "task answer", "task retry":
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
		failure := graph.GateFailed
		if command == "task answer" {
			failure = graph.NeedsInput
		}
		if err := s.FinishRun(context.Background(), run, "failed", failure, `{}`, store.Usage{}, time.Now()); err != nil {
			t.Fatal(err)
		}
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: failure, Question: "Choose?", MaxAttempts: 1})
	case "goal update":
		writeTestFile(t, filepath.Join(dir, "goal.json"), `{"id":"g","title":"changed","spec":"spec","tasks":[{"id":"t","title":"task","spec":"changed","touches":["t.txt"]}]}`)
		return dir, s, []string{"goal.json"}
	case "goal close":
		return dir, s, []string{"g", "split"}
	}
	if command == "task retry" {
		return dir, s, []string{"g/t"}
	}
	return dir, s, []string{"g/t", "Option A"}
}

func wakeWriteSnapshot(s *store.Store, command string) error {
	ctx := context.Background()
	task, err := s.Task(ctx, graph.TaskRef{GoalID: "g", ID: "t"})
	if err != nil {
		return err
	}
	want := graph.ReadyStatus
	if command == "goal close" {
		want = graph.Blocked
	}
	if task.Status != want {
		return fmt.Errorf("wake before transition: %+v", task)
	}
	if command == "goal update" && task.Spec != "changed" {
		return fmt.Errorf("wake before update: %+v", task)
	}
	if strings.HasPrefix(command, "task ") {
		runs, err := s.Runs(ctx, graph.TaskRef{GoalID: "g", ID: "t"}, nil)
		if err != nil {
			return err
		}
		events, err := s.Events(ctx, runs[0].ID)
		if err != nil {
			return err
		}
		if len(events) == 0 {
			return fmt.Errorf("wake before note commit")
		}
	}
	return nil
}

func TestWritesConnectWakePort(t *testing.T) {
	t.Parallel()
	for _, command := range []string{"task answer", "task retry", "task tell", "goal add", "goal update", "goal close"} {
		t.Run(command, func(t *testing.T) { testWakeWrite(t, command, false, false) })
		t.Run(command+"/engine off", func(t *testing.T) { testWakeWrite(t, command, false, true) })
	}
	for _, command := range []string{"task answer", "task retry", "task tell", "goal close"} {
		t.Run("UI/"+command, func(t *testing.T) { testWakeWrite(t, command, true, false) })
		t.Run("UI/"+command+"/engine off", func(t *testing.T) { testWakeWrite(t, command, true, true) })
	}
}

func testWakeWrite(t *testing.T, command string, uiPost, closed bool) {
	dir, s, values := wakeWriteSetup(t, command)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	address := listener.Addr().String()
	observed := make(chan error, 1)
	if closed {
		listener.Close()
	} else {
		go func() {
			conn, err := listener.Accept()
			if err == nil {
				err = wakeWriteSnapshot(s, command)
				if err == nil {
					_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
					var data [1]byte
					_, readErr := conn.Read(data[:])
					if !errors.Is(readErr, io.EOF) {
						err = fmt.Errorf("write client did not close: %v", readErr)
					}
				}
				conn.Close()
			}
			observed <- err
		}()
	}
	if uiPost {
		form := url.Values{}
		key := "task"
		if command == "goal close" {
			key = "goal"
		}
		form.Set(key, values[0])
		if len(values) == 2 {
			key = "text"
			if command == "goal close" {
				key = "reason"
			}
			form.Set(key, values[1])
		}
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:1234/"+strings.ReplaceAll(command, " ", "/"), strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		out := httptest.NewRecorder()
		uiHandler(s, dir, "127.0.0.1:1234", address).ServeHTTP(out, req)
		if out.Code != 200 {
			t.Fatalf("UI write: %d %s", out.Code, out.Body)
		}
	} else {
		var stderr bytes.Buffer
		args := append(strings.Fields(command), values...)
		code := executeWithIssues(context.Background(), args, dir, io.Discard, &stderr, address, testIssues())
		if code != 0 {
			t.Fatalf("write: %d %s", code, stderr.String())
		}
	}
	if !closed {
		select {
		case err := <-observed:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(15 * time.Second):
			t.Fatal("write did not connect wake port")
		}
	}
	if err := wakeWriteSnapshot(s, command); err != nil {
		t.Fatal(err)
	}
}

func TestWakePortDropsFailedClients(t *testing.T) {
	t.Parallel()
	conn, peer := net.Pipe()
	defer peer.Close()
	done := make(chan struct{})
	port := &wakePort{clients: map[net.Conn]chan struct{}{conn: done}}
	go port.read(conn, done)
	// Closing the read end yields a read error rather than the peer's EOF.
	_ = conn.Close()
	awaitSignal(t, done)
	awaitPortClients(t, port, 0)
	_ = peer.SetReadDeadline(time.Now().Add(3 * time.Second))
	var data [1]byte
	if _, err := peer.Read(data[:]); !errors.Is(err, io.EOF) {
		t.Fatalf("failed connection was not closed: %v", err)
	}
}

func TestWakePortDropsClosedConns(t *testing.T) {
	t.Parallel()
	port, err := openWakePort("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	accepted := make(chan struct{}, 101)
	go port.serve(func() { accepted <- struct{}{} })
	t.Cleanup(port.close)
	address := port.listener.Addr().String()
	for range 100 {
		connectWake(address)
		awaitSignal(t, accepted)
	}
	awaitPortClients(t, port, 0)
	conn, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	awaitSignal(t, accepted)
	awaitPortClients(t, port, 1)
	port.close()
	awaitPortClients(t, port, 0)
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	var data [1]byte
	n, err := conn.Read(data[:])
	var timeout net.Error
	if n != 0 || err == nil || errors.As(err, &timeout) && timeout.Timeout() {
		t.Fatalf("engine shutdown not visible to persistent client: %q %v", data[:n], err)
	}
}

func awaitPortClients(t *testing.T, port *wakePort, want int) {
	deadline := time.NewTimer(15 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for {
		port.mu.Lock()
		n := len(port.clients)
		port.mu.Unlock()
		if n == want {
			return
		}
		select {
		case <-tick.C:
		case <-deadline.C:
			t.Fatalf("wake clients=%d, want %d", n, want)
		}
	}
}

func TestFailedWritesDoNotConnectWakePort(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	seedTask(t, s)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	a := arguments{command: "task answer", values: []string{"g/t", "invalid"}, wakeAt: listener.Addr().String()}
	if code, _ := databaseCommand(context.Background(), a, dir, dir, io.Discard); code == 0 {
		t.Fatal("invalid answer accepted")
	}
	listener.(*net.TCPListener).SetDeadline(time.Now().Add(50 * time.Millisecond))
	if conn, err := listener.Accept(); err == nil {
		conn.Close()
		t.Fatal("failed write emitted wake")
	}
}

func TestProjectWakeIsolation(t *testing.T) {
	record := endpointEvidence(t)
	for _, command := range []string{"task answer", "task retry", "task tell", "task grant", "goal add", "goal update", "goal issue", "goal close", "goal stop", "goal start", "start", "stop"} {
		modes := []bool{false}
		if command != "goal update" && command != "goal issue" {
			modes = append(modes, true)
		}
		for _, viaUI := range modes {
			t.Run(fmt.Sprintf("%s/UI=%t", command, viaUI), func(t *testing.T) { projectWakeCommand(t, command, viaUI) })
		}
		record("%s available entrypoints: both targets isolated, same IDs", command)
	}
	t.Run("provider and child quota", projectWakeProviders)
	record("account-switch, provider headers and child quota refresh/poll use target endpoint")
	t.Run("compare registration", projectWakeCompare)
	record("compare registration uses target endpoint and fake role catalog")
	t.Run("console writes", projectWakeSettings)
	record("credits, limits, provider login/order/disconnect and account refresh are isolated")
	t.Run("long-lived consumers", projectWakeRetarget)
	record("long-lived console and Telegram re-read replacement, reject foreign records")
	t.Run("SSE reconnect", projectWakeStream)
	record("two SSE streams isolated; A replacement address re-read without B wake")
}

func projectWakeInputs(t *testing.T, project string, s *store.Store, command string) []string {
	if command == "goal add" {
		writeTestFile(t, filepath.Join(project, "goal.json"), `{"id":"g","title":"goal","spec":"spec","tasks":[{"id":"t","title":"task","spec":"spec","touches":["t.txt"]}]}`)
		return []string{"goal.json"}
	}
	ref := seedTask(t, s)
	run := seedRun(t, s, "implement", 1)
	switch command {
	case "task answer", "task retry", "task grant":
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
		failure := graph.GateFailed
		if command == "task answer" {
			failure = graph.NeedsInput
		}
		if command == "task grant" {
			failure = graph.BudgetExhausted
		}
		if err := s.FinishRun(context.Background(), run, "failed", failure, `{}`, store.Usage{}, time.Now()); err != nil {
			t.Fatal(err)
		}
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: failure, Question: "Choose?", LimitReached: command == "task grant", MaxAttempts: 1})
		if command == "task retry" {
			return []string{"g/t"}
		}
	case "goal update":
		writeTestFile(t, filepath.Join(project, "goal.json"), `{"id":"g","title":"changed","spec":"spec","tasks":[{"id":"t","title":"task","spec":"changed","touches":["t.txt"]}]}`)
		return []string{"goal.json"}
	case "goal close":
		return []string{"g", "split"}
	case "goal stop", "goal start", "goal issue":
		return []string{"g"}
	case "start", "stop":
		return nil
	}
	return []string{"g/t", "Option A"}
}

func projectWakeCommand(t *testing.T, command string, viaUI bool) {
	a, sa := executionTestProject(t)
	b, sb := executionTestProject(t)
	va, vb := projectWakeInputs(t, a, sa, command), projectWakeInputs(t, b, sb, command)
	la, lb := endpointListener(t, a), endpointListener(t, b)
	for _, item := range []struct {
		project       string
		s             *store.Store
		values        []string
		target, other *net.TCPListener
	}{{a, sa, va, la, lb}, {b, sb, vb, lb, la}} {
		if viaUI {
			projectWakePost(t, item.project, item.s, command, item.values)
		} else {
			var stderr bytes.Buffer
			args := append(strings.Fields(command), item.values...)
			issues := testIssues()
			if command == "goal issue" {
				issues.host.(*issueHost).onCreate = func() { item.target = replaceEndpointListener(t, item.project) }
			}
			code := executeWithIssues(context.Background(), args, item.project, io.Discard, &stderr, wakeAddress, issues)
			if code != 0 {
				t.Fatalf("command %s: %d %s", command, code, stderr.String())
			}
		}
		conn := acceptEndpoint(t, item.target)
		conn.Close()
		quietEndpoint(t, item.other)
		if strings.HasPrefix(command, "task ") || command == "goal update" || command == "goal close" {
			if err := wakeWriteSnapshot(item.s, command); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func projectWakePost(t *testing.T, project string, s *store.Store, command string, values []string) {
	path := "/" + strings.ReplaceAll(command, " ", "/")
	body, content := "", "application/json"
	switch command {
	case "start", "stop", "goal stop", "goal start":
		path = "/execution"
		control, err := s.ExecutionControl(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		scope, action, target := "project", command, ""
		if strings.HasPrefix(command, "goal ") {
			scope, action, target = "goal", strings.TrimPrefix(command, "goal "), values[0]
		}
		body = executionBody(consoleProjectSources(project).Sources[0].ID, scope, action, target, control.Generation)
	case "goal add":
		data, err := os.ReadFile(filepath.Join(project, values[0]))
		if err != nil {
			t.Fatal(err)
		}
		body = string(data)
	default:
		form := url.Values{}
		fields := uiWriteFields(command)
		for i, field := range fields {
			form.Set(field, values[i])
		}
		body, content = form.Encode(), "application/x-www-form-urlencoded"
	}
	r := httptest.NewRequest("POST", "http://127.0.0.1:1234"+path, strings.NewReader(body))
	r.Header.Set("Content-Type", content)
	signals := newConsoleSignals()
	c := newConsoleControl(context.Background(), project, wakeAddress, signals)
	c.issues = testIssues()
	out := httptest.NewRecorder()
	uiHandlerControl(s, project, "127.0.0.1:1234", wakeAddress, signals, c).ServeHTTP(out, r)
	if out.Code != 200 {
		t.Fatalf("%s: %d %s", path, out.Code, out.Body)
	}
}

func projectWakeProviders(t *testing.T) {
	a, sa := executionTestProject(t)
	b, sb := executionTestProject(t)
	la, lb := endpointListener(t, a), endpointListener(t, b)
	for _, item := range []struct {
		project       string
		s             *store.Store
		target, other *net.TCPListener
	}{{a, sa, la, lb}, {b, sb, lb, la}} {
		p := newFileProvider(item.project, slog.New(slog.NewTextHandler(io.Discard, nil)))
		p.store = item.s
		p.wakeAccountSwitch("codex")
		conn := acceptEndpoint(t, item.target)
		conn.Close()
		quietEndpoint(t, item.other)
		p.saveQuota(context.Background(), "codex", codex.Quota{Plan: "fixture"})
		conn = acceptEndpoint(t, item.target)
		conn.Close()
		quietEndpoint(t, item.other)
		writeTestFile(t, filepath.Join(item.project, ".theora", "config", "codex-auth.json"), `{}`)
		ctx, cancel := context.WithCancel(context.Background())
		signals := &childSignals{project: item.project, ctx: ctx, cancel: cancel, store: item.s, now: time.Now, query: func(context.Context, string) (codex.Quota, error) { return codex.Quota{Plan: "queried"}, nil }}
		signals.refresh()
		conn = acceptEndpoint(t, item.target)
		conn.Close()
		quietEndpoint(t, item.other)
		signals.close()
		quotas, err := item.s.Quotas(context.Background())
		if err != nil || len(quotas) != 1 || quotas[0].Plan != "queried" {
			t.Fatal(quotas, err)
		}
	}
}

func projectWakeCompare(t *testing.T) {
	a, sa := executionTestProject(t)
	b, sb := executionTestProject(t)
	la, lb := endpointListener(t, a), endpointListener(t, b)
	for _, item := range []struct {
		project       string
		s             *store.Store
		target, other *net.TCPListener
	}{{a, sa, la, lb}, {b, sb, lb, la}} {
		goal, tasks, edges, err := graph.ParseGoalSpec([]byte(`{"id":"source","title":"source","spec":"spec","tasks":[{"id":"one","title":"one","spec":"spec","touches":["one"]},{"id":"two","title":"two","spec":"spec","touches":["two"]}]}`))
		if err != nil {
			t.Fatal(err)
		}
		if err := item.s.AddGoal(context.Background(), goal, tasks, edges); err != nil {
			t.Fatal(err)
		}
		for _, task := range []string{"one", "two"} {
			compareRun(t, item.s, task, "implement", 1, 1, strings.Repeat("1", 40), "succeeded")
			compareRun(t, item.s, task, "merge", 1, 1, strings.Repeat("2", 40), "succeeded")
		}
		cfg := config.Default(item.project, config.DefaultRoles(item.project))
		code, err := addCompare(context.Background(), item.s, comparePlanJSON("test", "a", "b"), cfg, io.Discard, "", compareCatalog, slog.New(slog.NewTextHandler(io.Discard, nil)))
		if code != 0 || err != nil {
			t.Fatal(code, err)
		}
		conn := acceptEndpoint(t, item.target)
		conn.Close()
		quietEndpoint(t, item.other)
	}
}

func projectWakeStream(t *testing.T) {
	a, sa := executionTestProject(t)
	b, sb := executionTestProject(t)
	la, lb := endpointListener(t, a), endpointListener(t, b)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	as, bs := newConsoleSignals(), newConsoleSignals()
	ae, be := projectEventStream(t, ctx, a, sa, as), projectEventStream(t, ctx, b, sb, bs)
	awaitConsoleEvent(t, ae, "changed")
	awaitConsoleEvent(t, be, "changed")
	retry := make(chan time.Time)
	stopped := make(chan struct{})
	bstopped := make(chan struct{})
	go func() { defer close(stopped); as.watchTicks(ctx, a, wakeAddress, retry, nil) }()
	go func() { defer close(bstopped); bs.watchTicks(ctx, b, wakeAddress, nil, nil) }()
	ac, bc := acceptEndpoint(t, la), acceptEndpoint(t, lb)
	defer bc.Close()
	awaitConsoleEvent(t, ae, "changed")
	awaitConsoleEvent(t, ae, "engine")
	awaitConsoleEvent(t, be, "changed")
	awaitConsoleEvent(t, be, "engine")
	if _, err := ac.Write([]byte("\n")); err != nil {
		t.Fatal(err)
	}
	as.change(a, []string{"tasks"})
	awaitConsoleEvent(t, ae, "changed")
	select {
	case event := <-be:
		t.Fatal("A notified B", event)
	case <-time.After(30 * time.Millisecond):
	}
	if err := ac.Close(); err != nil {
		t.Fatal(err)
	}
	awaitConsoleEvent(t, ae, "changed")
	awaitConsoleEvent(t, ae, "engine")
	// A new listener and atomic publication replace only A's destination.
	port, err := openWakePort("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer port.listener.Close()
	if _, err := publishExecutionEndpoint(a, port); err != nil {
		t.Fatal(err)
	}
	retry <- time.Now()
	next := acceptEndpoint(t, port.listener.(*net.TCPListener))
	defer next.Close()
	awaitConsoleEvent(t, ae, "changed")
	awaitConsoleEvent(t, ae, "engine")
	quietEndpoint(t, la)
	quietEndpoint(t, lb)
	if _, err := bc.Write([]byte("\n")); err != nil {
		t.Fatal(err)
	}
	bs.change(b, []string{"tasks"})
	awaitConsoleEvent(t, be, "changed")
	select {
	case event := <-ae:
		t.Fatal("B notified A", event)
	case <-time.After(30 * time.Millisecond):
	}
	cancel()
	for _, done := range []chan struct{}{stopped, bstopped} {
		select {
		case <-done:
		case <-time.After(9 * time.Second):
			t.Fatal("watch did not stop")
		}
	}
}

func projectEventStream(t *testing.T, ctx context.Context, project string, s *store.Store, signals *consoleSignals) <-chan string {
	server := httptest.NewUnstartedServer(nil)
	server.Config.Handler = uiHandlerSignals(s, project, server.Listener.Addr().String(), wakeAddress, signals)
	server.Start()
	t.Cleanup(server.Close)
	r, err := http.NewRequestWithContext(ctx, "GET", server.URL+"/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := server.Client().Do(r)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatal(resp.Status, resp.Header)
	}
	events := make(chan string, 20)
	go func() {
		defer close(events)
		scanner := bufio.NewScanner(resp.Body)
		for scanner.Scan() {
			if event := strings.TrimPrefix(scanner.Text(), "event: "); event == "changed" || event == "engine" || event == "ui" {
				select {
				case events <- event:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return events
}

func startComparisonChild(t *testing.T, deps engine.Deps) (context.CancelFunc, <-chan error) {
	// Waits carry their own limits; a whole-life deadline cut long scenarios under gate load (T-519).
	ctx, cancel := context.WithCancel(context.Background())
	done, finished := make(chan error, 1), make(chan struct{})
	e := engine.New(deps)
	resetEndpoint := comparisonWakePort(t, deps.ProjectPath, e.Wake)
	go func() {
		defer close(finished)
		err := e.Run(ctx)
		resetEndpoint()
		done <- err
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-finished:
		case <-time.After(30 * time.Second):
			t.Error("comparison engine did not finish cleanup")
		}
	})
	return cancel, done
}
