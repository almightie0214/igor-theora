package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func (f *uiTestClock) after(delay time.Duration) (<-chan time.Time, func()) {
	alarm := uiTestAlarm{delay, make(chan time.Time, 1), make(chan struct{})}
	f.alarms <- alarm
	return alarm.fire, func() {
		select {
		case <-alarm.stopped:
		default:
			close(alarm.stopped)
		}
	}
}

func (f *uiTestClock) now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.at
}

func (f *uiTestClock) set(seconds int, pid int, ready bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.at = time.Unix(100+int64(seconds), 0)
	f.row = consoleRow{"pid": pid, "next_ready": ready}
}

func (f *uiTestClock) state(context.Context, string) (consoleRow, error) {
	f.mu.Lock()
	row := consoleRow{"pid": f.row["pid"], "next_ready": f.row["next_ready"]}
	f.mu.Unlock()
	f.reads <- row
	return row, nil
}

func caseUIExitOnStateNotice(t *testing.T) {
	testHome(t)
	c, f, cancel, result := uiExitFixture(t)
	defer cancel()
	expected := c.binary
	t.Run("installed-revision", uiInstalledRevision)
	t.Run("source-project", uiSourceRevision)
	f.set(0, 10, true)
	c.signals.change(c.home, []string{"run.state"})
	alarm := nextUIAlarm(t, f, 15*time.Second)
	<-f.reads
	c.signals.change(c.home, []string{"events"})
	c.signals.change(c.home+"-other", []string{"run.state"})
	f.set(15, 10, true)
	alarm.fire <- f.now()
	select {
	case next := <-result:
		if next != expected {
			t.Fatal(next)
		}
	case <-contractContext(t).Done():
		row, code, err := c.lifecycle(t.Context(), "/ui/update", consoleTarget{Path: c.home})
		t.Fatalf("no replacement after one notice and fifteen fake seconds: %v %d %v", row, code, err)
	}
	<-f.reads
	select {
	case <-f.reads:
		t.Fatal("unrelated notice read UI state")
	default:
	}
	select {
	case <-alarm.stopped:
	default:
		t.Fatal("timer not stopped on exit")
	}
	for suffix, expected := range map[string]string{".build": "building", ".new": "candidate"} {
		data, err := os.ReadFile(c.binary + suffix)
		if err != nil || string(data) != expected {
			t.Fatal("UI changed build engine files", suffix, string(data), err)
		}
	}
	t.Log("one run.state notice, one 15s deadline, no further writes: fixed binary selected; build files and unrelated notices untouched")
}

func caseUIExitStateDeadlineReset(t *testing.T) {
	testHome(t)
	c, f, cancel, result := uiExitFixture(t)
	defer cancel()
	f.set(0, 10, true)
	c.signals.change(c.home, []string{"run.state"})
	first := nextUIAlarm(t, f, 15*time.Second)
	f.set(5, 11, true)
	c.signals.change(c.home, []string{"run.state"})
	second := nextUIAlarm(t, f, 15*time.Second)
	<-first.stopped
	f.set(10, 11, true)
	c.signals.change(c.home, []string{"run.state"})
	third := nextUIAlarm(t, f, 10*time.Second)
	<-second.stopped
	f.set(20, 11, false)
	third.fire <- f.now()

	for i := 0; i < 4; i++ {
		select {
		case <-f.reads:
		case <-contractContext(t).Done():
			t.Fatal("missing state recheck")
		}
	}
	select {
	case next := <-result:
		t.Fatal("unready child replaced UI", next)
	default:
	}
	cancel()
	select {
	case next := <-result:
		if next != "" {
			t.Fatal(next)
		}
	case <-contractContext(t).Done():
		t.Fatal("cancel did not exit")
	}
	<-third.stopped
}

func nextUIAlarm(t *testing.T, f *uiTestClock, delay time.Duration) uiTestAlarm {
	select {
	case alarm := <-f.alarms:
		if alarm.delay != delay {
			t.Fatal("deadline", alarm.delay, delay)
		}
		return alarm
	case <-contractContext(t).Done():
		t.Fatal("readiness did not schedule one check")
		return uiTestAlarm{}
	}
}

func uiExitFixture(t *testing.T) (*consoleControl, *uiTestClock, context.CancelFunc, <-chan string) {
	ctx, cancel := context.WithCancel(t.Context())
	project := t.TempDir()
	c := newConsoleControl(ctx, project, "", screenSignals(ctx, project))
	f := &uiTestClock{reads: make(chan consoleRow, 16), alarms: make(chan uiTestAlarm, 16)}
	f.set(0, 10, false)
	c.now, c.engineState = f.now, f.state
	c.binary = filepath.Join(project, "theora.exe")
	writeTestFile(t, c.binary, "installed UI")
	writeTestFile(t, c.binary+".build", "building")
	writeTestFile(t, c.binary+".new", "candidate")
	other := runtimePath(c.home, "new.exe")
	writeTestFile(t, other, "other UI")
	writeTestFile(t, runtimePath(c.home, "next"), other)
	result := make(chan string, 1)
	go func() {
		next, err := consoleUIExitWait(ctx, c, nil, f.after, nil)
		if err != nil {
			result <- "error: " + err.Error()
		} else {
			result <- next
		}
	}()
	t.Cleanup(cancel)
	select {
	case <-f.reads:
	case <-contractContext(t).Done():
		t.Fatal("startup state was not read")
	}
	return c, f, cancel, result
}

func uiInstalledRevision(t *testing.T) {
	testHome(t)
	for _, tc := range []struct {
		name, current, installed string
		ancestor                 bool
		want                     bool
	}{
		{"descendant", "ui-head", "installed-head", true, true},
		{"diverged", "ui-head", "installed-head", false, false},
		{"same", "ui-head", "ui-head", true, false},
		{"missing-installed", "ui-head", "", true, false},
		{"missing-ui", "", "installed-head", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			binary, err := binaryEntry()
			designOK(t, err)
			parent := parentState{Binary: binary, Installed: tc.installed, Revision: "parent-head"}
			source := t.TempDir()
			metadata := func(_ context.Context, project string, args ...string) ([]byte, error) {
				if project != source || !reflect.DeepEqual(args, []string{"merge-base", "--is-ancestor", tc.current, tc.installed}) {
					t.Fatal("readiness must compare UI startup revision to installed revision", project, args)
				}
				if !tc.ancestor {
					return nil, errors.New("not an ancestor")
				}
				return nil, nil
			}
			if got := consoleNextReady(t.Context(), source, tc.current, binary, parent, metadata); got != tc.want {
				t.Fatal("readiness", got, tc.want)
			}
		})
	}
}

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
			f.c.loginRun = func(context.Context, string, string, io.Writer) error {
				t.Error("closed UI started OAuth")
				return errors.New("unexpected login")
			}
			checkUIClosedAdmission(t, f.c)
			select {
			case log := <-f.logs:
				t.Fatal("unexpected shutdown warning", log)
			default:
			}
		})
	}
}

func caseUIShutdownWork(t *testing.T) {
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

func checkUIWorkClose(t *testing.T, kind string) {
	testHome(t)
	entered, canceled, release, ended := make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	t.Cleanup(unblock)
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
			f.c.loginRun = func(ctx context.Context, _, _ string, out io.Writer) error {
				fmt.Fprintln(out, "https://login.invalid/")
				hold(ctx)
				return ctx.Err()
			}
		} else if kind == "screen" {
			uiHoldScreen(t, f.c, hold)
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
			}
			resp, err := f.request(t, method, path, body)
			if err == nil {
				resp.Body.Close()
				t.Error("held HTTP work was not disconnected")
			}
		}()
	}
	awaitSignal(t, entered)
	conn := f.partial(t)
	f.post(t, "/ui/restart", "{}")
	awaitSignal(t, canceled)
	f.forced(t, conn)
	checkUIClosedAdmission(t, f.c)
	unblock()
	awaitSignal(t, requestDone)
	f.finish(t, nil, true)
}

func checkUIWorkJoin(t *testing.T, kind string) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		c := newConsoleControl(ctx, t.TempDir(), "", newConsoleSignals(ctx))
		entered, release := make(chan struct{}), make(chan struct{})
		hold := func() {
			close(entered)
			<-ctx.Done()
			<-release
		}
		if kind == "OAuth" {
			c.loginRun = func(context.Context, string, string, io.Writer) error {
				hold()
				return ctx.Err()
			}
			go func() {
				_, _, _ = c.provider(t.Context(), "/provider/connect", []byte(`{"provider":"codex"}`), consoleTarget{Path: c.home})
			}()
		} else {
			h := c.handler(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hold() }))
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

func uiHoldScreen(t *testing.T, c *consoleControl, hold func(context.Context)) *screenSource {
	registry := consoleProjectSources(c.home)
	source, err := registry.resolve("")
	designOK(t, err)
	src := c.signals.screenSource(registry, source)
	src.load = func(ctx context.Context, _ screenView, _ []string) (screenView, error) {
		hold(ctx)
		return screenView{}, ctx.Err()
	}
	t.Cleanup(func() { c.signals.screenRemove(src, nil) })
	return src
}

func checkUIScreenJoin(t *testing.T) {
	project, s := projectStore(t)
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		c := newConsoleControl(ctx, project, "", newConsoleSignals(ctx))
		entered := make(chan struct{})
		src := uiHoldScreen(t, c, func(readCtx context.Context) {
			close(entered)
			<-readCtx.Done()
		})
		// Also release a detached source on a failing assertion, without hiding the missing UI cancellation.
		defer src.cancel()
		h := c.handler(uiHandlerControl(s, project, "127.0.0.1:1234", "", c.signals, c))
		response := make(chan string, 1)
		go func() { response <- projectRequest(h, "GET", "/events", "", "").Body.String() }()
		<-entered
		joined := make(chan struct{})
		go func() { c.joinWork(); close(joined) }()
		synctest.Wait()
		select {
		case <-joined:
			t.Error("UI join returned during screen base read")
		default:
		}
		cancel()
		synctest.Wait()
		select {
		case body := <-response:
			if body != ": base read failed\n\n" {
				t.Error("screen did not close through base failure", body)
			}
		default:
			t.Error("UI cancellation did not end screen base read")
		}
		select {
		case <-joined:
		default:
			t.Error("UI join did not finish after screen cancellation")
		}
	})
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

type uiShutdownTest struct {
	c          *consoleControl
	address    string
	client     *http.Client
	done       chan error
	logs       chan string
	starts     int
	startError error
	workEnded  <-chan struct{}
}

func newUIShutdown(t *testing.T, configure func(*uiShutdownTest)) *uiShutdownTest {
	project, s := projectStore(t)
	ctx, cancel := context.WithCancel(contractContext(t))
	c := newConsoleControl(ctx, project, "", newConsoleSignals(ctx))
	c.tray = trayNoop
	c.shutdownWait = 20 * time.Millisecond
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	f := &uiShutdownTest{c: c, address: address, client: &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}, done: make(chan error, 1), logs: make(chan string, 4)}
	c.logger = slog.New(slog.NewJSONHandler(accountLogSink(func(data []byte) { f.logs <- string(data) }), nil))
	ready := make(chan struct{})
	var once sync.Once
	c.engineState = func(context.Context, string) (consoleRow, error) {
		once.Do(func() { close(ready) })
		return consoleRow{"state": "stopped"}, nil
	}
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
	go func() { defer close(closed); f.done <- c.serveConsole(ctx, cancel, s, address, "") }()
	t.Cleanup(func() { cancel(); c.joinWork(); <-closed; f.client.CloseIdleConnections() })
	select {
	case <-ready:
	case err := <-f.done:
		t.Fatal("UI startup failed", err)
	case <-contractContext(t).Done():
		t.Fatal("UI startup timed out")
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
	conn, err := (&net.Dialer{}).DialContext(contractContext(t), "tcp", f.address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if deadline, ok := t.Deadline(); ok {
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

func (f *uiShutdownTest) forced(t *testing.T, conn net.Conn) {
	select {
	case line := <-f.logs:
		if !strings.Contains(line, `"level":"WARN"`) || !strings.Contains(line, `"msg":"ui shutdown forced"`) || !strings.Contains(line, `"error":"context deadline exceeded"`) {
			t.Fatal(line)
		}
	case <-contractContext(t).Done():
		t.Fatal("missing forced shutdown warning")
	}
	data, err := io.ReadAll(conn)
	var networkError net.Error
	if len(data) != 0 || errors.As(err, &networkError) && networkError.Timeout() {
		t.Fatal("partial connection not closed", string(data), err)
	}
}

func (f *uiShutdownTest) finish(t *testing.T, want error, started bool) {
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

type uiTestAlarm struct {
	delay   time.Duration
	fire    chan time.Time
	stopped chan struct{}
}

type uiTestClock struct {
	mu     sync.Mutex
	at     time.Time
	row    consoleRow
	reads  chan consoleRow
	alarms chan uiTestAlarm
}
