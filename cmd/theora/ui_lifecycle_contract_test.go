package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

func caseUIShutdown(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		forced, stop, startError bool
	}{
		{name: "graceful restart"},
		{name: "forced restart", forced: true},
		{name: "forced stop", forced: true, stop: true},
		{name: "launch failure", forced: true, startError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testHome(t)
			launchErr := errors.New("launch failed")
			f := newUIShutdown(t, func(f *uiShutdownTest) {
				if tc.startError {
					f.startError = launchErr
				}
			})
			var conn net.Conn
			if tc.forced {
				conn = f.partial(t)
			}
			path := "/ui/restart"
			if tc.stop {
				path = "/ui/stop"
			}
			f.post(t, path, "{}")
			if tc.forced {
				f.forced(t, conn)
			}
			want := error(nil)
			if tc.startError {
				want = launchErr
			}
			f.finish(t, want, !tc.stop)
			// An active ctx isolates the closed-admission rule from cancellation.
			f.c.ctx = contractContext(t)
			f.c.loginRun = func(context.Context, string, string, string, io.Writer) error {
				t.Error("closed UI started OAuth")
				return errors.New("unexpected login")
			}
			checkUIClosedAdmission(t, f.c)
			f.noWarning(t)
		})
	}
}

func caseUIShutdownWork(t *testing.T) {
	t.Run("read", func(t *testing.T) {
		t.Run("join", checkUIReadJoin)
		t.Run("forced", func(t *testing.T) { checkUIWorkClose(t, "read") })
	})
	t.Run("streams", checkUIStreamsDrain)
	for _, kind := range []string{"OAuth", "write", "screen"} {
		t.Run(kind, func(t *testing.T) {
			t.Run("join", func(t *testing.T) {
				testHome(t)
				if kind == "screen" {
					checkUIScreenJoin(t)
				} else {
					checkUIWorkJoin(t, kind)
				}
			})
			t.Run("forced", func(t *testing.T) { checkUIWorkClose(t, kind) })
		})
	}
}

func checkUIReadJoin(t *testing.T) {
	testHome(t)
	t.Setenv("PATH", t.TempDir()) // The read uses only the injected model catalog.
	entered, release := make(chan struct{}), make(chan struct{})
	f := newUIShutdown(t, func(f *uiShutdownTest) {
		f.c.shutdownWait = time.Second
		f.c.models = func(ctx context.Context, _, provider string) (consoleModelList, error) {
			if provider != "codex" {
				return consoleModelList{}, nil
			}
			if ctx.Value(uiShutdownValue{}) != "ui value" {
				t.Error("request lost the UI context value")
			}
			close(entered)
			select {
			case <-release:
			case <-ctx.Done():
			}
			if err := ctx.Err(); err != nil {
				t.Error("UI canceled an admitted read", err)
				return consoleModelList{}, err
			}
			return consoleModelList{IDs: []string{"shutdown-read-result"}}, nil
		}
	})
	done := make(chan struct{})
	go func() {
		defer close(done)
		resp, err := f.request(t, "GET", "/api/settings/models", "")
		if err != nil {
			t.Error("admitted read disconnected", err)
			return
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"shutdown-read-result"`) {
			t.Error("admitted read lost its response", resp.StatusCode, string(body), err)
		}
	}()
	awaitSignal(t, entered)
	f.stop()
	close(release)
	awaitSignal(t, done)
	f.finish(t, nil, false)
	f.noWarning(t)
}

func checkUIStreamsDrain(t *testing.T) {
	testHome(t)
	f := newUIShutdown(t, func(f *uiShutdownTest) { f.c.shutdownWait = time.Second })
	design, _ := seedDesignStream(t, f.store)
	var streams []*bufio.Reader
	for _, stream := range []struct{ path, event string }{{"/events", "base"}, {design, "snapshot"}} {
		resp, err := f.request(t, "GET", stream.path, "")
		designOK(t, err)
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "text/event-stream" {
			t.Fatal(stream.path, resp.StatusCode, resp.Header)
		}
		lines := bufio.NewReader(resp.Body)
		for {
			line, err := lines.ReadString('\n')
			designOK(t, err)
			if line == "event: "+stream.event+"\n" {
				break
			}
		}
		streams = append(streams, lines)
	}
	f.stop()
	f.finish(t, nil, false)
	f.noWarning(t) // Shutdown only finishes without force after both handlers return.
	for _, stream := range streams {
		if _, err := io.Copy(io.Discard, stream); err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Error("stream did not end with server shutdown", err)
		}
	}
}

func checkUIWorkClose(t *testing.T, kind string) {
	testHome(t)
	if kind == "read" {
		t.Setenv("PATH", t.TempDir())
	}
	entered, canceled, release, ended := make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	t.Cleanup(unblock)
	var releaseSource func()
	f := newUIShutdown(t, func(f *uiShutdownTest) {
		f.workEnded = ended
		hold := func(ctx context.Context) {
			close(entered)
			<-ctx.Done()
			close(canceled)
			select {
			case <-release:
			case <-contractContext(t).Done():
			}
			close(ended)
		}
		if kind == "OAuth" {
			f.c.loginRun = func(ctx context.Context, _, _, _ string, out io.Writer) error {
				fmt.Fprintln(out, "https://login.invalid/")
				hold(ctx)
				return ctx.Err()
			}
		} else if kind == "screen" {
			_, releaseSource = uiHoldScreen(t, f.c, hold)
		} else if kind == "read" {
			f.c.models = func(ctx context.Context, _, provider string) (consoleModelList, error) {
				if provider == "codex" && ctx.Err() == nil {
					hold(ctx)
				}
				return consoleModelList{}, ctx.Err()
			}
		} else {
			f.c.projectAdd = func(ctx context.Context, _ arguments, _ string, _ io.Writer) (int, error) {
				hold(ctx)
				return 1, ctx.Err()
			}
		}
	})
	// Unblock before the fixture cleanup joins its still-running work.
	defer unblock()
	requestDone := make(chan struct{})
	if kind == "OAuth" {
		f.post(t, "/provider/connect", `{"provider":"codex"}`)
		close(requestDone)
	} else {
		go func() {
			defer close(requestDone)
			method, path, body := "POST", "/project/add", fmt.Sprintf(`{"name":"new","path":%q}`, t.TempDir())
			if kind == "screen" {
				method, path, body = "GET", "/events", ""
			} else if kind == "read" {
				method, path, body = "GET", "/api/settings/models", ""
			}
			resp, err := f.request(t, method, path, body)
			if err == nil {
				resp.Body.Close()
				t.Error("held HTTP work was not disconnected")
			}
		}()
	}
	awaitSignal(t, entered)
	if releaseSource != nil {
		releaseSource()
	}
	conn := f.partial(t)
	f.post(t, "/ui/restart", "{}")
	f.forced(t, conn)
	awaitSignal(t, canceled)
	// Check disconnect while the handler is still held, then let the join finish.
	awaitSignal(t, requestDone)
	checkUIClosedAdmission(t, f.c)
	unblock()
	f.finish(t, nil, true)
	awaitSignal(t, ended)
}

func checkUIWorkJoin(t *testing.T, kind string) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		c := newConsoleControl(ctx, t.TempDir(), "", newConsoleSignals(ctx))
		entered, release := make(chan struct{}), make(chan struct{})
		hold := func(work context.Context) {
			close(entered)
			<-release
			if got := work.Err(); (got != nil) != (kind == "OAuth") {
				t.Error("unexpected work context after UI cancellation", got)
			}
		}
		if kind == "OAuth" {
			c.loginRun = func(work context.Context, _, _, _ string, _ io.Writer) error {
				hold(work)
				return work.Err()
			}
			go func() {
				_, _, _ = c.provider(t.Context(), "/provider/connect", []byte(`{"provider":"codex"}`), consoleTarget{Path: c.home})
			}()
		} else {
			h := c.handler(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { hold(r.Context()) }))
			go func() { consolePost(h, "/settings/limits", `{}`) }()
		}
		<-entered
		cancel()
		joined := make(chan struct{})
		go func() { c.joinWork(); close(joined) }()
		// Wait establishes that joinWork is blocked while the admitted job cannot return.
		synctest.Wait()
		select {
		case <-joined:
			t.Error("UI join returned before admitted work")
		default:
		}
		close(release)
		synctest.Wait()
		select {
		case <-joined:
		default:
			t.Error("UI join did not finish after admitted work returned")
		}
	})
}

func uiHoldScreen(t *testing.T, c *consoleControl, hold func(context.Context)) (*screenSource, func()) {
	registry := consoleProjectSources(c.home)
	source, err := registry.resolve("")
	designOK(t, err)
	src, err := c.signals.screenSource(t.Context(), registry, source)
	designOK(t, err)
	src.load = func(ctx context.Context, _ screenView, _ []string) (screenView, error) {
		hold(ctx)
		return screenView{}, ctx.Err()
	}
	var once sync.Once
	release := func() { once.Do(func() { c.signals.screenRemove([]*screenSource{src}, nil) }) }
	t.Cleanup(release)
	return src, release
}

func checkUIScreenJoin(t *testing.T) {
	project, s := projectStore(t)
	for _, phase := range []string{"base", "work", "write", "flush"} {
		for _, cancellation := range []string{"request", "UI"} {
			t.Run(phase+"/"+cancellation, func(t *testing.T) {
				if phase == "write" || phase == "flush" {
					checkUIScreenSendJoin(t, project, s, phase, cancellation)
				} else {
					checkUIScreenSourceJoin(t, project, s, phase, cancellation)
				}
			})
		}
	}
}

func checkUIClosedAdmission(t *testing.T, c *consoleControl) {
	_, code, err := c.provider(contractContext(t), "/provider/connect", []byte(`{"provider":"codex"}`), consoleTarget{Path: c.home})
	if code != 409 || err == nil || err.Error() != "UI가 종료 중입니다" {
		t.Fatal(code, err)
	}
	called := false
	h := c.handler(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
	r := consolePost(h, "/settings/limits", `{"max_parallel_tasks":2}`)
	if r.Code != 503 || called || !strings.Contains(r.Body.String(), "UI가 종료 중입니다") {
		t.Fatal(r.Code, r.Body, called)
	}
}

type uiShutdownValue struct{}

type uiShutdownTest struct {
	c          *consoleControl
	store      *store.Store
	stop       context.CancelFunc
	address    string
	client     *http.Client
	done       chan error
	logs       chan string
	starts     int
	startError error
	workEnded  <-chan struct{}
}

func newUIShutdown(t *testing.T, configure func(*uiShutdownTest)) *uiShutdownTest {
	t.Helper()
	// A restart notice is already sent by the time the process stops; the wait before stopping is shortened.
	shortenWait(t, &uiNoticeWait, 50*time.Millisecond)
	project, s := projectStore(t)
	ctx, cancel := context.WithCancel(context.WithValue(contractContext(t), uiShutdownValue{}, "ui value"))
	c := newConsoleControl(ctx, project, "", newConsoleSignals(ctx))
	c.shutdownWait = 20 * time.Millisecond
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	f := &uiShutdownTest{c: c, store: s, stop: cancel, address: address, client: &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}, done: make(chan error, 1), logs: make(chan string, 4)}
	c.logger = slog.New(slog.NewJSONHandler(accountLogSink(func(data []byte) { f.logs <- string(data) }), nil))
	c.start = func(binary string, args []string, dir, log string) (int, func() error, error) {
		f.starts++
		if binary != c.binary || !reflect.DeepEqual(args, []string{"ui"}) || dir != project || log != "ui.log" {
			t.Error(binary, args, dir, log)
		}
		if f.workEnded != nil {
			select {
			case <-f.workEnded:
			default:
				t.Error("launched before UI work ended")
			}
		}
		if !f.cleaned(t) {
			return 0, nil, errors.New("UI cleanup incomplete")
		}
		return 1, func() error { return nil }, f.startError
	}
	configure(f)
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		f.done <- c.serveConsole(ctx, cancel, s, address, "")
	}()
	t.Cleanup(func() {
		cancel()
		awaitSignal(t, closed)
		f.client.CloseIdleConnections()
	})
	for {
		response, err := f.request(t, "GET", "/run", "")
		if err == nil {
			response.Body.Close()
			break
		}
		select {
		case err := <-f.done:
			t.Fatal("UI startup failed", err)
		case <-contractContext(t).Done():
			t.Fatal("UI startup timed out")
		default:
		}
	}
	if readUIPID(runtimePath(project, "ui.pid")) != os.Getpid() {
		t.Fatal("missing live UI pid")
	}
	path, err := changeAddressPath()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("missing live change hub", err)
	}
	return f
}

func (f *uiShutdownTest) request(t *testing.T, method, path, body string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(contractContext(t), method, "http://"+f.address+path, strings.NewReader(body))
	if err != nil {
		t.Error(err)
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	return f.client.Do(req)
}

func (f *uiShutdownTest) post(t *testing.T, path, body string) {
	t.Helper()
	resp, err := f.request(t, "POST", path, body)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != 200 {
		t.Fatal(path, resp.StatusCode, string(data), err)
	}
}

func (f *uiShutdownTest) partial(t *testing.T) net.Conn {
	t.Helper()
	conn, err := (&net.Dialer{}).DialContext(contractContext(t), "tcp", f.address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if deadline, ok := contractDeadline(t); ok {
		_ = conn.SetDeadline(deadline)
	}
	if _, err := io.WriteString(conn, "GET / HTTP/1.1\r\nHost:"); err != nil {
		t.Fatal(err)
	}
	// A subsequent complete request puts the partial connection inside Serve's accept loop before exit.
	resp, err := f.request(t, "GET", "/run", "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if err != nil || resp.StatusCode != 200 {
		t.Fatal(resp.StatusCode, err)
	}
	return conn
}

func (f *uiShutdownTest) noWarning(t *testing.T) {
	t.Helper()
	select {
	case log := <-f.logs:
		t.Fatal("unexpected shutdown warning", log)
	default:
	}
}

func (f *uiShutdownTest) forceWarning(t *testing.T) {
	t.Helper()
	line := awaitSignal(t, f.logs)
	if !strings.Contains(line, `"level":"WARN"`) || !strings.Contains(line, `"msg":"ui shutdown forced"`) || !strings.Contains(line, `"error":"context deadline exceeded"`) {
		t.Fatal(line)
	}
}

func (f *uiShutdownTest) forced(t *testing.T, conn net.Conn) {
	t.Helper()
	f.forceWarning(t)
	data, err := io.ReadAll(conn)
	var networkError net.Error
	if len(data) != 0 || errors.As(err, &networkError) && networkError.Timeout() {
		t.Fatal("partial connection not closed", string(data), err)
	}
}

func (f *uiShutdownTest) finish(t *testing.T, want error, started bool) {
	t.Helper()
	select {
	case err := <-f.done:
		if !errors.Is(err, want) {
			t.Fatal("UI result", err, want)
		}
	case <-contractContext(t).Done():
		t.Fatal("UI did not finish")
	}
	count := 0
	if started {
		count = 1
	}
	if f.starts != count {
		t.Fatal("UI launches", f.starts, count)
	}
	f.cleaned(t)
}

func (f *uiShutdownTest) cleaned(t *testing.T) bool {
	clean := true
	if _, err := os.Stat(runtimePath(f.c.home, "ui.pid")); !errors.Is(err, os.ErrNotExist) {
		t.Error("UI pid still published", err)
		clean = false
	}
	path, err := changeAddressPath()
	if err != nil {
		t.Error(err)
		return false
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Error("change hub still published", err)
		clean = false
	}
	listener, err := net.Listen("tcp", f.address)
	if err != nil {
		t.Error("UI listener still held", err)
		clean = false
	} else {
		listener.Close()
	}
	f.c.signals.mu.Lock()
	defer f.c.signals.mu.Unlock()
	if len(f.c.signals.notices) != 0 {
		t.Error("project watches still subscribed")
		clean = false
	}
	return clean
}
