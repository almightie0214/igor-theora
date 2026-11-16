package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestBrowserServe(t *testing.T) {
	for _, tc := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"arguments", checkBrowserServeArguments},
		{"command and replacement", checkBrowserServeCommand},
		{"failure", checkBrowserServeFailure},
		{"deadline", checkBrowserServeDeadline},
		{"static", checkBrowserServeStatic},
		{"static roles", checkBrowserServeStaticRoles},
		{"run cleanup and result", checkBrowserServeRun},
		{"stop joins", checkBrowserServeStopJoins},
		{"console", checkBrowserServeConsole},
	} {
		t.Run(tc.name, tc.check)
	}
}

func browserServeSpec(t *testing.T) Spec {
	t.Helper()
	s, _ := testSpec(t)
	s.Clock = &toolClock{armed: make(chan toolAlarm, 128)}
	s.Browser = &BrowserAccess{Root: filepath.Join(t.TempDir(), "browser"), lifetime: t.Context(), CommandServe: true,
		Launch: func(context.Context, string, []string, io.Writer) (BrowserProcess, error) {
			t.Error("serve launched browser")
			return nil, errors.New("unexpected browser launch")
		}}
	t.Cleanup(func() {
		if err := s.Browser.close(); err != nil {
			t.Error(err)
		}
	})
	return s
}

func browserServeCall(t *testing.T, s Spec, argv []string) string {
	t.Helper()
	args := map[string]any{"action": "serve"}
	if argv != nil {
		args["argv"] = argv
	}
	raw, _ := json.Marshal(args)
	out, denied, _ := browserToolInvoke(t, s, string(raw))
	if denied || strings.Contains(out, "tool_error:") {
		t.Fatalf("serve: %s", out)
	}
	_, body, _ := strings.Cut(out, "\nurl: ")
	_, body, _ = strings.Cut(body, "\n")
	var result struct{ Origin string }
	if json.Unmarshal([]byte(body), &result) != nil || !strings.HasPrefix(result.Origin, "http://127.0.0.1:") {
		t.Fatalf("no origin: %s", out)
	}
	return result.Origin
}

func checkBrowserServeArguments(t *testing.T) {
	s := browserServeSpec(t)
	s.Browser.Start = func(context.Context, string, []string, io.Writer) (BrowserProcess, error) {
		t.Error("invalid argv started process")
		return nil, errors.New("unexpected")
	}
	for _, raw := range []string{
		`{"action":"serve","argv":["server"]}`,
		`{"action":"serve","argv":[]}`,
		`{"action":"serve","argv":null}`,
		`{"action":"serve","argv":["","{port}"]}`,
		`{"action":"serve","argv":["server",null,"{port}"]}`,
		`{"action":"serve","argv":["server",42,"{port}"]}`,
		`{"action":"serve","argv":"server {port}"}`,
		`{"action":"serve","url":"http://example.com/"}`,
		`{"action":"text","argv":["server","{port}"]}`,
	} {
		out, denied, _ := browserToolInvoke(t, s, raw)
		if denied || !strings.Contains(out, "tool_error:") {
			t.Fatalf("%s: %s", raw, out)
		}
	}
	if s.Browser.served {
		t.Fatal("invalid argv marked served")
	}
}

type browserServeProcess struct {
	browserFakeProcess
	server   *http.Server
	joined   chan struct{}
	stopping chan struct{}
	release  <-chan struct{}
}

func (p *browserServeProcess) Stop() error {
	if p.stopping != nil {
		close(p.stopping)
	}
	if p.release != nil {
		<-p.release
	}
	if p.server != nil {
		_ = p.server.Close()
		<-p.joined
	}
	return p.browserFakeProcess.Stop()
}

func browserServeStart(argv []string, out io.Writer) (*browserServeProcess, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:"+argv[1])
	if err != nil {
		return nil, err
	}
	p := &browserServeProcess{browserFakeProcess: browserFakeProcess{done: make(chan struct{})}, joined: make(chan struct{})}
	p.server = &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTeapot)
		_, _ = io.WriteString(w, "served")
	})}
	_, _ = io.WriteString(out, "server ready\n")
	go func() { defer close(p.joined); _ = p.server.Serve(listener) }()
	return p, nil
}

func browserServeProxyStatus(t *testing.T, b *BrowserAccess, origin string, want int) {
	t.Helper()
	if b.proxy == nil {
		t.Fatal("missing browser proxy")
	}
	conn, _, resp := proxyTestRequest(t, b.proxy, "GET "+origin+"/ HTTP/1.1\r\nHost: localhost\r\n\r\n")
	defer conn.Close()
	defer resp.Body.Close()
	if resp.StatusCode != want {
		t.Fatalf("%s: status %d want %d", origin, resp.StatusCode, want)
	}
}

func checkBrowserServeCommand(t *testing.T) {
	s, _, _ := browserToolFixture(t, nil)
	s.Browser.CommandServe = true
	var processes []*browserServeProcess
	var lifetimes []context.Context
	input := []string{"server", "{port}", "--origin=http://127.0.0.1:{port}", "{port}:{port}"}
	s.Browser.Start = func(ctx context.Context, dir string, argv []string, out io.Writer) (BrowserProcess, error) {
		if dir != s.Worktree {
			return nil, fmt.Errorf("wrong dir %s", dir)
		}
		port := argv[1]
		if n, err := strconv.Atoi(port); err != nil || n <= 0 {
			return nil, fmt.Errorf("wrong port %s", port)
		}
		want := []string{"server", port, "--origin=http://127.0.0.1:" + port, port + ":" + port}
		if !reflect.DeepEqual(argv, want) {
			return nil, fmt.Errorf("unexpanded argv: %v", argv)
		}
		if len(processes) > 0 && processes[len(processes)-1].stops != 1 {
			return nil, errors.New("previous process not stopped")
		}
		p, err := browserServeStart(argv, out)
		if err == nil {
			processes = append(processes, p)
			lifetimes = append(lifetimes, ctx)
		}
		return p, err
	}
	first := browserServeCall(t, s, input)
	if err := lifetimes[0].Err(); err != nil {
		t.Fatalf("serve inherited action cancellation: %v", err)
	}
	if s.Browser.session != nil || s.Browser.proxy != nil {
		t.Fatal("serve started browser or proxy")
	}
	if err := s.Browser.start(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	browserServeProxyStatus(t, s.Browser, first, http.StatusTeapot)
	second := browserServeCall(t, s, input)
	if first == second {
		t.Fatal("replacement reused old port")
	}
	browserServeProxyStatus(t, s.Browser, first, http.StatusForbidden)
	browserServeProxyStatus(t, s.Browser, second, http.StatusTeapot)
	if !reflect.DeepEqual(input, []string{"server", "{port}", "--origin=http://127.0.0.1:{port}", "{port}:{port}"}) {
		t.Fatal("argv mutated")
	}
	if err := s.Browser.close(); err != nil {
		t.Fatal(err)
	}
	for _, p := range processes {
		if p.stops != 1 {
			t.Fatalf("stop count %d", p.stops)
		}
	}
}

func checkBrowserServeFailure(t *testing.T) {
	t.Run("executable missing", func(t *testing.T) {
		s := browserServeSpec(t)
		raw, _ := json.Marshal(map[string]any{"action": "serve", "argv": []string{filepath.Join(s.Worktree, "missing-executable"), "{port}"}})
		out, denied, _ := browserToolInvoke(t, s, string(raw))
		if denied || !strings.Contains(out, "tool_error:") || s.Browser.served {
			t.Fatalf("missing executable: %s served=%v", out, s.Browser.served)
		}
	})
	for _, mode := range []string{"exited", "start error"} {
		t.Run(mode, func(t *testing.T) {
			s := browserServeSpec(t)
			s.Browser.proxy = proxyTestStart(t, t.Context(), WebAccess{})
			p := &browserFakeProcess{done: make(chan struct{})}
			port := ""
			s.Browser.Start = func(_ context.Context, _ string, argv []string, out io.Writer) (BrowserProcess, error) {
				port = argv[1]
				_, _ = io.WriteString(out, strings.Repeat("앞", 1000)+"specific failure tail")
				close(p.done)
				if mode == "start error" {
					return p, errors.New("start failed")
				}
				return p, nil
			}
			out, denied, _ := browserToolInvoke(t, s, `{"action":"serve","argv":["server","{port}"]}`)
			if denied || !strings.Contains(out, "tool_error:") || !strings.HasSuffix(out, "specific failure tail") || strings.Contains(out, strings.Repeat("앞", 1000)) {
				t.Fatalf("failure output: %s", out)
			}
			if p.stops != 1 || !s.Browser.served {
				t.Fatalf("stops=%d served=%v", p.stops, s.Browser.served)
			}
			browserServeProxyStatus(t, s.Browser, "http://127.0.0.1:"+port, http.StatusForbidden)
		})
	}
}

func checkBrowserServeDeadline(t *testing.T) {
	for _, mode := range []string{"no listener", "no response", "exits during response"} {
		t.Run(mode, func(t *testing.T) { checkBrowserServeWait(t, mode) })
	}
}

func checkBrowserServeWait(t *testing.T, mode string) {
	s := browserServeSpec(t)
	clock := s.Clock.(*toolClock)
	p := &browserFakeProcess{done: make(chan struct{})}
	arrived := make(chan struct{})
	var server *http.Server
	var port string
	s.Browser.Start = func(_ context.Context, _ string, argv []string, out io.Writer) (BrowserProcess, error) {
		port = argv[1]
		if mode != "no listener" {
			listener, err := net.Listen("tcp", "127.0.0.1:"+port)
			if err != nil {
				return nil, err
			}
			server = &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				close(arrived)
				<-r.Context().Done()
			})}
			go func() { _ = server.Serve(listener) }()
		}
		return p, nil
	}
	finished := make(chan string, 1)
	go func() {
		out, _, _ := executeToolObserved(t.Context(), s, call("browser", `{"action":"serve","argv":["server","{port}"]}`), nil)
		finished <- out
	}()
	alarm, err := clock.next(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if alarm.at.Sub(clock.Now()) != 60*time.Second {
		t.Fatalf("deadline %s", alarm.at.Sub(clock.Now()))
	}
	if mode == "no listener" {
		poll, err := clock.next(t.Context())
		if err != nil || poll.at.Sub(clock.Now()) != 200*time.Millisecond {
			t.Fatalf("poll=%v err=%v", poll.at, err)
		}
	} else {
		awaitSignal(t, arrived, "readiness request")
	}
	clock.advance(59 * time.Second)
	select {
	case out := <-finished:
		t.Fatalf("early timeout: %s", out)
	default:
	}
	if mode == "exits during response" {
		close(p.done)
	} else {
		clock.advance(time.Second)
	}
	out := awaitSignal(t, finished, "readiness failure")
	if server != nil {
		_ = server.Close()
	}
	if !strings.Contains(out, "tool_error:") || p.stops != 1 || s.Browser.commandPort != 0 {
		t.Fatalf("deadline failure: %s stops=%d port=%s", out, p.stops, port)
	}
}

func browserServeGet(t *testing.T, origin, path string, want int, body string) {
	t.Helper()
	transport := &http.Transport{Proxy: nil, DisableKeepAlives: true}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport}
	req, err := http.NewRequestWithContext(loopContext(t), http.MethodGet, origin+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != want || (body != "" && string(data) != body) {
		t.Fatalf("%s: status=%d body=%q err=%v", path, resp.StatusCode, data, err)
	}
}

func checkBrowserServeStatic(t *testing.T) {
	s := browserServeSpec(t)
	for name, text := range map[string]string{"index.html": "home", "app.js": "script", "sub/index.html": "nested", ".git/config": "private git", ".theora/x": "private state"} {
		putSkillText(t, filepath.Join(s.Worktree, name), text)
	}
	if err := os.Mkdir(filepath.Join(s.Worktree, "empty"), 0700); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	putSkillText(t, filepath.Join(outside, "x"), "outside")
	for link, target := range map[string]string{"public-link": filepath.Join(s.Worktree, ".theora"), "git-link": filepath.Join(s.Worktree, ".git"), "outside": outside, "public": filepath.Join(s.Worktree, "sub")} {
		toolDirectoryLink(t, target, filepath.Join(s.Worktree, link))
	}
	origin := browserServeCall(t, s, nil)
	if next := browserServeCall(t, s, nil); next != origin {
		t.Fatalf("origin changed: %s to %s", origin, next)
	}
	for _, tc := range []struct{ path, body string }{{"/", "home"}, {"/index.html", "home"}, {"/app.js", "script"}, {"/sub/", "nested"}, {"/public/", "nested"}} {
		browserServeGet(t, origin, tc.path, http.StatusOK, tc.body)
	}
	for _, path := range []string{"/.git/config", "/.theora/x", "/.GIT./x", "/public-link/x", "/git-link/config", "/outside/x", "/empty/", "/missing", "/../app.js", "/%2e%2e/app.js"} {
		browserServeGet(t, origin, path, http.StatusNotFound, "")
	}
	if s.Browser.served {
		t.Fatal("static serve marked command served")
	}
	if _, err := os.Stat(s.Browser.Root); !os.IsNotExist(err) {
		t.Fatalf("static serve created profile: %v", err)
	}
}

func checkBrowserServeStaticRoles(t *testing.T) {
	for _, role := range []string{"advisor", "cause"} {
		s := browserServeSpec(t)
		s.Role, s.Browser.CommandServe = role, false
		starts := 0
		s.Browser.Start = func(context.Context, string, []string, io.Writer) (BrowserProcess, error) {
			starts++
			return nil, errors.New("unexpected")
		}
		out, denied, _ := browserToolInvoke(t, s, `{"action":"serve","argv":["server","{port}"]}`)
		if !denied || !strings.Contains(out, "tool_denied:") || starts != 0 {
			t.Fatalf("%s: %s starts=%d", role, out, starts)
		}
		putSkillText(t, filepath.Join(s.Worktree, "index.html"), role)
		browserServeGet(t, browserServeCall(t, s, nil), "/", http.StatusOK, role)
	}
}

func checkBrowserServeRun(t *testing.T) {
	for _, mode := range []string{"unused", "static", "command", "failed startup", "error", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			s := browserServeSpec(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var process *browserServeProcess
			var address string
			s.Browser.Start = func(ctx context.Context, dir string, argv []string, out io.Writer) (BrowserProcess, error) {
				if mode == "failed startup" {
					process = &browserServeProcess{browserFakeProcess: browserFakeProcess{done: make(chan struct{})}}
					close(process.done)
					return process, nil
				}
				var err error
				process, err = browserServeStart(argv, out)
				address = "127.0.0.1:" + argv[1]
				return process, err
			}
			args := `{"action":"serve","argv":["server","{port}"]}`
			if mode == "static" {
				args = `{"action":"serve"}`
			}
			p := &queuedProvider{responses: []codex.Response{response(call("browser", args)), response(roleEnd("implementer"))}}
			if mode == "unused" {
				p.responses = p.responses[1:]
			}
			p.before = func() {
				if len(p.requests) != 2 {
					return
				}
				if mode == "static" {
					address = "127.0.0.1:" + strconv.Itoa(s.Browser.static.port)
				}
				if mode == "cancel" {
					cancel()
				}
				if mode == "error" {
					p.err = errors.New("provider failed")
				}
			}
			s.Provider = p
			result, err := Run(ctx, s)
			if mode == "error" || mode == "cancel" {
				if err == nil {
					t.Fatal("missing failure")
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if mode == "failed startup" && !strings.Contains(skillOutput(t, p.requests[1].Items, "browser"), "tool_error:") {
				t.Fatal("startup failure did not reach the next request")
			}
			want := mode != "unused" && mode != "static"
			if result.BrowserServed != want {
				t.Fatalf("served=%v want=%v", result.BrowserServed, want)
			}
			if process != nil && process.stops != 1 {
				t.Fatalf("Stop not finished: %d", process.stops)
			}
			if address != "" {
				conn, err := (&net.Dialer{}).DialContext(loopContext(t), "tcp", address)
				if err == nil {
					conn.Close()
					t.Fatal("serve still accepts after Run")
				}
			}
		})
	}
}

func checkBrowserServeStopJoins(t *testing.T) {
	s := browserServeSpec(t)
	release := make(chan struct{})
	stopping := make(chan struct{})
	s.Browser.Start = func(_ context.Context, _ string, argv []string, out io.Writer) (BrowserProcess, error) {
		p, err := browserServeStart(argv, out)
		if err == nil {
			p.stopping, p.release = stopping, release
		}
		return p, err
	}
	s.Provider = &queuedProvider{responses: []codex.Response{response(call("browser", `{"action":"serve","argv":["server","{port}"]}`)), response(roleEnd("implementer"))}}
	finished := make(chan error, 1)
	go func() { _, err := Run(t.Context(), s); finished <- err }()
	awaitSignal(t, stopping, "Stop entry")
	select {
	case err := <-finished:
		t.Fatalf("Run returned before Stop finished: %v", err)
	default:
	}
	close(release)
	if err := awaitSignal(t, finished, "Run after Stop"); err != nil {
		t.Fatal(err)
	}
}

func checkBrowserServeConsole(t *testing.T) {
	s := browserServeSpec(t)
	var output io.Writer
	s.Browser.Start = func(_ context.Context, _ string, argv []string, out io.Writer) (BrowserProcess, error) {
		output = out
		return browserServeStart(argv, out)
	}
	browserServeCall(t, s, []string{"server", "{port}"})
	first, _, _ := browserToolInvoke(t, s, `{"action":"console"}`)
	if !strings.Contains(first, "server ready") {
		t.Fatal(first)
	}
	_, _ = io.WriteString(output, "new output")
	second, _, _ := browserToolInvoke(t, s, `{"action":"console"}`)
	if !strings.Contains(second, "new output") || strings.Contains(second, "server ready") {
		t.Fatal(second)
	}
	third, _, _ := browserToolInvoke(t, s, `{"action":"console"}`)
	if strings.Contains(third, "new output") || !strings.HasSuffix(third, "dropped_bytes: 0\n") {
		t.Fatal(third)
	}
	_, _ = io.WriteString(output, strings.Repeat("x", 100000)+"last output")
	last, _, _ := browserToolInvoke(t, s, `{"action":"console"}`)
	if !strings.Contains(last, "dropped_bytes:") || strings.Contains(last, "dropped_bytes: 0") {
		t.Fatal("missing drop accounting")
	}
}
