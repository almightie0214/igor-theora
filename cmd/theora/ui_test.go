package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func checkUIResponse(t *testing.T, server *httptest.Server, method, path string, code int, want string) string {
	req, err := http.NewRequest(method, server.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "127.0.0.1:7470"
	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != code || !strings.Contains(string(body), want) {
		t.Fatalf("%s %s: %d %q %v", method, path, resp.StatusCode, body, err)
	}
	if code == http.StatusMethodNotAllowed && resp.Header.Get("Allow") != "GET" {
		t.Fatalf("%s Allow = %q; want GET", path, resp.Header.Get("Allow"))
	}
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("%s lacks no-store: %v", path, resp.Header)
	}
	if path == "/" {
		if resp.Header.Get("Content-Type") != "text/html; charset=utf-8" {
			t.Fatal(resp.Header)
		}
	} else if resp.Header.Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Fatal(resp.Header)
	}
	return string(body)
}

func TestUIServesStatusLogAndRunState(t *testing.T) {
	dir, s := projectStore(t)
	ref := seedTask(t, s)
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	id := seedRun(t, s, "implement", 1)
	if err := s.AppendEvent(context.Background(), id, "note", `{"message":"hello"}`, time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(context.Background(), id, "succeeded", "", `{}`, store.Usage{Input: 10, CachedInput: 6, Output: 3}, time.Date(2026, 1, 2, 3, 5, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	seedRun(t, s, "review", 1)
	server := httptest.NewServer(uiHandler(s, dir, "127.0.0.1:7470", testWakeAddress(t)))
	defer server.Close()
	check := func(method, path string, code int, want string) string {
		return checkUIResponse(t, server, method, path, code, want)
	}
	page := check("GET", "/", 200, "<title>Theora · 로컬 콘솔</title>")
	for _, asset := range []string{"/static/console.css", "/static/console.js"} {
		if !strings.Contains(page, asset) {
			t.Fatalf("page lacks %s", asset)
		}
	}
	for _, goal := range []string{"", "g"} {
		t.Run("tables/"+goal, func(t *testing.T) {
			var want bytes.Buffer
			var args []string
			if goal != "" {
				args = []string{goal}
			}
			if err := statusOutput(context.Background(), s, args, &want, dir); err != nil {
				t.Fatal(err)
			}
			path := "/status"
			if goal != "" {
				path += "/" + goal
			}
			if got := checkUIResponse(t, server, "GET", path, 200, "g/t"); got != want.String() {
				t.Fatalf("status differs: %q != %q", got, want.String())
			}
			want.Reset()
			if err := usageOutput(context.Background(), s, args, &want, ""); err != nil {
				t.Fatal(err)
			}
			path = "/usage"
			if goal != "" {
				path += "/" + goal
			}
			if got := checkUIResponse(t, server, "GET", path, 200, "TOTAL"); got != want.String() {
				t.Fatalf("usage differs: %q != %q", got, want.String())
			}
		})
	}
	for _, tc := range []struct {
		query   string
		attempt int
		run     int64
	}{
		{"", 0, 0}, {"?attempt=1", 1, 0},
		{fmt.Sprintf("?attempt=1&run=%d", id), 1, id}, {"?attempt=2", 2, 0},
	} {
		a := arguments{values: []string{"g/t"}, attempt: tc.attempt, run: tc.run}
		var want bytes.Buffer
		if code, err := logOutput(context.Background(), s, a, &want); code != 0 || err != nil {
			t.Fatalf("logOutput: %d %v", code, err)
		}
		if got := check("GET", "/log/g/t"+tc.query, 200, ""); got != want.String() {
			t.Fatalf("log differs: %q != %q", got, want.String())
		}
	}
	check("GET", "/log/g/t", 200, "g/t/a1/implement-r1")
	for _, path := range []string{
		"/log/g/t?attempt=0", "/log/g/t?attempt=-1", "/log/g/t?attempt=bad",
		"/log/g/t?run=0", "/log/g/t?run=-1", "/log/g/t?run=bad", "/log/g/t?run=999",
		"/log/g/t?run=9223372036854775808", "/log/g/t?attempt=", "/log/g/t?run=1&run=2",
		"/log/g/t?raw=true", "/log/g/t?attempt=%ZZ", "/log/g/", "/status/missing", "/log/g/missing", "/usage/missing",
	} {
		check("GET", path, 400, "")
	}
	check("POST", "/status", 405, "")
	check("PUT", "/run", 405, "")
	check("GET", "/nope", 404, "")
	check("POST", "/usage", 405, "")
	check("GET", "/usage/", 404, "")
	check("GET", "/usage/g/extra", 404, "")
	check("GET", "/status/g/extra", 404, "")
	check("GET", "/log/g/t/extra", 404, "")
	check("GET", "/run", 200, "stopped")
	lock := filepath.Join(dir, ".theora", "data", "run.lock")
	writeTestFile(t, lock, fmt.Sprint(os.Getpid()))
	check("GET", "/run", 200, fmt.Sprintf("running %d", os.Getpid()))
	writeTestFile(t, lock, "unreadable pid")
	check("GET", "/run", 200, "stopped")
	child := exec.Command(os.Args[0], "-test.run=^$")
	if err := child.Run(); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, lock, fmt.Sprint(child.Process.Pid))
	check("GET", "/run", 200, "stopped")
}

func TestUIRejectsForeignHost(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	handler := uiHandler(s, dir, "127.0.0.1:7470", testWakeAddress(t))
	for _, host := range []string{"evil.example:7470", "127.0.0.1:8080", "", "127.0.0.1:7470", "localhost:7470"} {
		for _, tc := range []struct {
			method, path string
			code         int
			body         string
		}{
			{"GET", "/", http.StatusOK, consoleIndex(t)},
			{"GET", "/run", http.StatusOK, "stopped"},
			{"POST", "/status", http.StatusMethodNotAllowed, "GET only\n"},
			{"GET", "/nope", http.StatusNotFound, "404 page not found\n"},
			{"GET", "/log/g/t?attempt=0", http.StatusBadRequest, "attempt must be a positive integer\n"},
		} {
			t.Run(host+"/"+tc.method+tc.path, func(t *testing.T) {
				req := httptest.NewRequest(tc.method, "http://127.0.0.1:7470"+tc.path, nil)
				req.Host = host
				resp := httptest.NewRecorder()
				handler.ServeHTTP(resp, req)
				code, body := tc.code, tc.body
				if host != "127.0.0.1:7470" && host != "localhost:7470" {
					code, body = http.StatusForbidden, "forbidden host\n"
				}
				if resp.Code != code || resp.Body.String() != body {
					t.Fatalf("response: %d %q; want %d %q", resp.Code, resp.Body.String(), code, body)
				}
				if got := resp.Header().Get("Cache-Control"); got != "no-store" {
					t.Fatalf("Cache-Control = %q; want no-store", got)
				}
			})
		}
	}
}

func TestUICancellationStopsServer(t *testing.T) {
	t.Parallel()
	dir, _ := projectStore(t)
	lock := filepath.Join(dir, ".theora", "data", "run.lock")
	pid := fmt.Sprint(os.Getpid())
	writeTestFile(t, lock, pid)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	address, done := uiTestStart(t, ctx, dir, testWakeAddress(t), nil)
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(18 * time.Second):
			t.Error("UI did not stop")
		}
	})
	cancel()
	select {
	case res := <-done:
		done <- res
		if res != nil {
			t.Fatalf("UI cancellation: %v", res)
		}
	case <-time.After(18 * time.Second):
		t.Fatal("UI did not return after cancellation")
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		t.Fatalf("port not released: %v", err)
	}
	listener.Close()
	if data, err := os.ReadFile(lock); err != nil || string(data) != pid {
		t.Fatalf("UI modified run.lock: %q %v", data, err)
	}
}

func waitUIReady(t *testing.T, project, address, pid string, done chan error) error {
	client := &http.Client{Timeout: 3 * time.Second}
	req, err := http.NewRequest(http.MethodGet, "http://"+address+"/run", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = address
	// Outlasts listenConsole's five-second give-up plus one client timeout, so a
	// busy bind is an exit error rather than a start timeout.
	timer := time.NewTimer(24 * time.Second)
	defer timer.Stop()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		if err, exited := uiTestDone(done); exited {
			return uiTestEarlyExit(t, err)
		}
		if uiTestRunReady(t, client, req, project, pid) {
			return nil
		}
		select {
		case <-timer.C:
			if err, exited := uiTestDone(done); exited {
				return uiTestEarlyExit(t, err)
			}
			t.Fatal("UI did not start")
		case <-ticker.C:
		}
	}
}

func uiTestDone(done chan error) (error, bool) {
	select {
	case err := <-done:
		return err, true
	default:
		return nil, false
	}
}

func uiTestEarlyExit(t *testing.T, err error) error {
	if err == nil {
		t.Fatalf("UI exited before ready: %v", err)
	}
	return err
}

// uiTestRunReady reports whether this attempt's console is serving /run.
// A response before that console has bound belongs to whoever holds the port
// and is not this attempt's result.
func uiTestRunReady(t *testing.T, client *http.Client, req *http.Request, project, pid string) bool {
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	body, readErr := io.ReadAll(resp.Body)
	resp.Body.Close()
	if readErr == nil && resp.StatusCode == http.StatusOK && string(body) == "running "+pid && uiTestBound(project, pid) {
		return true
	}
	if uiTestBound(project, pid) {
		t.Fatalf("run state: %d %q %v", resp.StatusCode, body, readErr)
	}
	return false
}

func uiTestBound(project, pid string) bool {
	data, err := os.ReadFile(runtimePath(project, "ui.pid"))
	return err == nil && pid != "" && strings.TrimSpace(string(data)) == pid
}

// uiTestStart starts the console and waits until /run reports this process.
// A bind failure before ready picks another loopback port, at most five times.
// ports, when non-nil, supplies each attempt; otherwise a free port is chosen.
func uiTestStart(t *testing.T, ctx context.Context, project, wakeAt string, ports func() (string, error)) (string, chan error) {
	pid := fmt.Sprint(os.Getpid())
	var done chan error
	address, err := startOnTestPort(ports, func(address string) error {
		done = make(chan error, 1)
		go func(address string, done chan error) {
			done <- uiAtAddress(ctx, project, address, wakeAt)
		}(address, done)
		return waitUIReady(t, project, address, pid, done)
	})
	if err != nil {
		t.Fatalf("UI exited before ready: %v", err)
	}
	return address, done
}

// startOnTestPort runs start on a loopback port. If start returns before the
// server is ready because the address is in use, it picks another port and
// tries again, at most five times. Other errors are returned for the caller
// to fail as before. ports, when non-nil, supplies each attempt.
func startOnTestPort(ports func() (string, error), start func(address string) error) (string, error) {
	var last error
	for try := 0; try < 5; try++ {
		var address string
		var err error
		if ports != nil {
			address, err = ports()
		} else {
			address, err = listenUITestPort()
		}
		if err != nil {
			return "", err
		}
		if err = start(address); err == nil {
			return address, nil
		}
		last = err
		if !uiListenBusy(err) {
			return "", err
		}
	}
	return "", last
}

func listenUITestPort() (string, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	address := listener.Addr().String()
	err = listener.Close()
	return address, err
}

func uiListenBusy(err error) bool {
	if errors.Is(err, syscall.EADDRINUSE) {
		return true
	}
	var op *net.OpError
	return errors.As(err, &op) && op.Op == "listen"
}

func TestUIRefusesBusyPort(t *testing.T) {
	t.Parallel()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	address := listener.Addr().String()
	_, port, err := net.SplitHostPort(address)
	if err != nil {
		t.Fatal(err)
	}
	dir, _ := projectStore(t)
	err = uiAtAddress(context.Background(), dir, address, testWakeAddress(t))
	code := resultCode(err)
	if code != 1 || err == nil || !strings.Contains(err.Error(), port+" 포트를 쓰는 프로세스를 종료하라") {
		t.Fatalf("busy port: %d %v", code, err)
	}
}

type uiPostCase struct {
	action, state, target, text string
	status                      int
}

func TestUIAnswerRetryClosePost(t *testing.T) {
	t.Parallel()
	for _, tc := range []uiPostCase{
		{"answer", "question", "g/t", "Option A", 200},
		{"retry", "blocked", "g/t", "", 200},
		{"close", "ready", "g", "replaced", 200},
		{"close", "blocked", "g", "replaced", 200},
		{"answer", "question-no-run", "g/t", "Option A", 500},
		{"answer", "blocked", "g/t", "Option A", 409},
		{"answer", "ready", "g/t", "Option A", 409},
		{"retry", "ready", "g/t", "", 409},
		{"retry", "running", "g/t", "", 409},
		{"close", "running", "g", "replaced", 409},
		{"answer", "ready", "g/missing", "Option A", 409},
		{"retry", "ready", "g/missing", "", 409},
		{"close", "ready", "missing", "replaced", 409},
		{"answer", "question", "g/t", " \t", 400},
		{"answer", "ready", "bad", "Option A", 400},
		{"retry", "ready", "", "", 400},
		{"close", "ready", "g", " \t", 400},
		{"close", "ready", "", "replaced", 400},
	} {
		t.Run(tc.action+"/"+tc.state+"/"+tc.target+"/"+tc.text, func(t *testing.T) {
			checkUIPostMatchesCLI(t, tc)
		})
	}
}

func uiPostStore(t *testing.T, state string) (string, *store.Store) {
	dir, s := projectStore(t)
	ref := seedTask(t, s)
	stage := "implement"
	if state == "question-no-run" {
		stage = "review"
	}
	id := seedRun(t, s, stage, 1)
	if state != "ready" {
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	}
	if state == "blocked" || strings.HasPrefix(state, "question") {
		failure := graph.GateFailed
		if strings.HasPrefix(state, "question") {
			failure = graph.NeedsInput
		}
		if err := s.FinishRun(context.Background(), id, "failed", failure, `{}`, store.Usage{}, time.Now()); err != nil {
			t.Fatal(err)
		}
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: failure, Question: "Choose?", MaxAttempts: 1})
	}
	return dir, s
}

func checkUIPostMatchesCLI(t *testing.T, tc uiPostCase) {
	dir, s := uiPostStore(t, tc.state)
	cliDir, cliStore := uiPostStore(t, tc.state)
	path, args := "/task/"+tc.action, []string{"task", tc.action, tc.target}
	form := url.Values{"task": {tc.target}}
	want := "ok"
	switch tc.action {
	case "answer", "tell":
		form.Set("text", tc.text)
		args = append(args, tc.text)
	case "close":
		path, args = "/goal/close", []string{"goal", "close", tc.target, tc.text}
		form = url.Values{"goal": {tc.target}, "reason": {tc.text}}
		want = "closed 1 tasks"
	}
	code, out, stderr := invoke(t, cliDir, args...)
	if tc.status != 200 {
		var entry struct {
			Error string `json:"error"`
		}
		if err := json.Unmarshal([]byte(stderr), &entry); err != nil || entry.Error == "" || code == 0 {
			t.Fatalf("CLI error: %d %q %v", code, stderr, err)
		}
		want = entry.Error + "\n"
	} else if code != 0 || stderr != "" || tc.action == "close" && out != "Closed 1 tasks\n" {
		t.Fatalf("CLI result: %d %q %q", code, out, stderr)
	}
	req := httptest.NewRequest("POST", "http://127.0.0.1:7470"+path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp := httptest.NewRecorder()
	uiHandler(s, dir, "127.0.0.1:7470", testWakeAddress(t)).ServeHTTP(resp, req)
	if resp.Code != tc.status || resp.Body.String() != want || resp.Header().Get("Content-Type") != "text/plain; charset=utf-8" || resp.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("POST result: %d %q %v; want %d %q", resp.Code, resp.Body.String(), resp.Header(), tc.status, want)
	}
	checkUIWrites(t, s, cliStore)
}

func checkUIWrites(t *testing.T, s, cli *store.Store) {
	ctx := context.Background()
	got, err := s.Tasks(ctx, "g")
	if err != nil {
		t.Fatal(err)
	}
	want, err := cli.Tasks(ctx, "g")
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("tasks differ: %+v != %+v (%v)", got, want, err)
	}
	gotEvents, err := s.Events(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	wantEvents, err := cli.Events(ctx, 1)
	if err != nil || len(gotEvents) != len(wantEvents) {
		t.Fatalf("events differ: %+v != %+v (%v)", gotEvents, wantEvents, err)
	}
	for i, event := range gotEvents {
		if event.Kind != wantEvents[i].Kind || event.Payload != wantEvents[i].Payload || !strings.Contains(event.Payload, `"by":"human"`) {
			t.Fatalf("note differs: %+v != %+v", event, wantEvents[i])
		}
	}
}

func TestUIRejectsForeignOrigin(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	seedTask(t, s)
	for _, origin := range []string{"absent", "http://127.0.0.1:18321", "http://localhost:18321", "http://evil.example:18321", "null", "", "https://localhost:18321", "http://localhost:7470", "http://localhost:18321/"} {
		t.Run(origin, func(t *testing.T) {
			req := httptest.NewRequest("POST", "http://localhost:18321/goal/close", strings.NewReader("goal=g&reason=local"))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			if origin != "absent" {
				req.Header.Set("Origin", origin)
			}
			resp := httptest.NewRecorder()
			uiHandler(s, dir, "127.0.0.1:18321", testWakeAddress(t)).ServeHTTP(resp, req)
			code := 403
			if origin == "absent" || origin == "http://127.0.0.1:18321" || origin == "http://localhost:18321" {
				code = 200 // Both local origins and requests without Origin can write.
			}
			if resp.Code != code {
				t.Fatalf("Origin %q: %d %q; want %d", origin, resp.Code, resp.Body.String(), code)
			}
		})
	}
}

func TestUIWriteNeedsPost(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	for _, path := range []string{"/task/answer", "/task/tell", "/task/retry", "/goal/close"} {
		req := httptest.NewRequest("GET", "http://127.0.0.1:7470"+path, nil)
		resp := httptest.NewRecorder()
		uiHandler(s, dir, "127.0.0.1:7470", testWakeAddress(t)).ServeHTTP(resp, req)
		if resp.Code != 405 || resp.Header().Get("Allow") != "POST" {
			t.Fatalf("GET %s: %d %v", path, resp.Code, resp.Header())
		}
	}
	for _, path := range []string{"/status", "/usage", "/nope"} {
		req := httptest.NewRequest("POST", "http://127.0.0.1:7470"+path, nil)
		resp := httptest.NewRecorder()
		uiHandler(s, dir, "127.0.0.1:7470", testWakeAddress(t)).ServeHTTP(resp, req)
		if resp.Code != 405 || resp.Header().Get("Allow") != "GET" {
			t.Fatalf("POST %s: %d %v", path, resp.Code, resp.Header())
		}
	}
}

func TestUIPostRejectsInvalidForms(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	seedTask(t, s)
	for _, tc := range []struct{ media, body string }{
		{"", "task=g/t"}, {"application/json", `{"task":"g/t"}`},
		{"text/plain", "task=g/t"}, {"multipart/form-data", "task=g/t"},
		{"application/x-www-form-urlencoded", "task=%ZZ"},
		{"application/x-www-form-urlencoded", "task=g/t&task=g/t"},
		{"application/x-www-form-urlencoded", "extra=bad&task=g/t"},
		{"application/x-www-form-urlencoded", ""},
	} {
		req := httptest.NewRequest("POST", "http://127.0.0.1:7470/task/retry?task=g/t", strings.NewReader(tc.body))
		req.Header.Set("Content-Type", tc.media)
		resp := httptest.NewRecorder()
		uiHandler(s, dir, "127.0.0.1:7470", testWakeAddress(t)).ServeHTTP(resp, req)
		if resp.Code != 400 || strings.Count(resp.Body.String(), "\n") != 1 {
			t.Fatalf("invalid form: %d %q", resp.Code, resp.Body.String())
		}
	}
}

func TestUITestsIgnoreRealPort(t *testing.T) {
	t.Parallel()
	listener, err := net.Listen("tcp", "127.0.0.1:7470")
	if err == nil {
		defer listener.Close()
	} else {
		// An already running UI (or other process) also supplies the busy-port condition.
		conn, dialErr := net.DialTimeout("tcp", "127.0.0.1:7470", time.Second)
		if dialErr != nil {
			t.Fatalf("cannot occupy real port: listen: %v; dial: %v", err, dialErr)
		}
		conn.Close()
	}
	t.Run("cancellation", TestUICancellationStopsServer)
	t.Run("busy", TestUIRefusesBusyPort)
}

func TestUITestStartRetriesBusyPort(t *testing.T) {
	t.Parallel()
	held, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	answered := make(chan struct{}, 1)
	occupier := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case answered <- struct{}{}:
		default:
		}
		http.NotFound(w, r)
	})}
	go func() { _ = occupier.Serve(held) }()
	t.Cleanup(func() { _ = occupier.Close() })
	dir, _ := projectStore(t)
	writeTestFile(t, filepath.Join(dir, ".theora", "data", "run.lock"), fmt.Sprint(os.Getpid()))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var tried []string
	address, done := uiTestStart(t, ctx, dir, testWakeAddress(t), func() (string, error) {
		if len(tried) == 0 {
			tried = append(tried, held.Addr().String())
			return held.Addr().String(), nil
		}
		next, err := listenUITestPort()
		if err != nil {
			return "", err
		}
		tried = append(tried, next)
		return next, nil
	})
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(18 * time.Second):
			t.Error("UI did not stop")
		}
	})
	select {
	case <-answered:
	default:
		t.Fatal("occupier did not answer")
	}
	readyLater := false
	for i, item := range tried {
		if i > 0 && item == address {
			readyLater = true
		}
	}
	if len(tried) < 2 || tried[0] != held.Addr().String() || !readyLater {
		t.Fatalf("ready %s, tried %v", address, tried)
	}
	if taken, err := net.Listen("tcp", held.Addr().String()); err == nil {
		taken.Close()
		t.Fatal("first port was not held")
	}
	client := &http.Client{Timeout: 3 * time.Second}
	req, err := http.NewRequest(http.MethodGet, "http://"+address+"/run", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = address
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, readErr := io.ReadAll(resp.Body)
	resp.Body.Close()
	if readErr != nil || resp.StatusCode != http.StatusOK || string(body) != "running "+fmt.Sprint(os.Getpid()) {
		t.Fatalf("second port not ready: %d %q %v", resp.StatusCode, body, readErr)
	}
}
