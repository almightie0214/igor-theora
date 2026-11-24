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
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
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
	awaitSignal(t, f.reads)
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
	awaitSignal(t, f.reads)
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
	awaitSignal(t, first.stopped)
	f.set(10, 11, true)
	c.signals.change(c.home, []string{"run.state"})
	third := nextUIAlarm(t, f, 10*time.Second)
	awaitSignal(t, second.stopped)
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
	awaitSignal(t, third.stopped)
}

func nextUIAlarm(t *testing.T, f *uiTestClock, delay time.Duration) uiTestAlarm {
	t.Helper()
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
	t.Helper()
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
		defer close(result)
		if err != nil {
			result <- "error: " + err.Error()
		} else {
			result <- next
		}
	}()
	t.Cleanup(func() {
		cancel()
		for range result {
		}
		c.joinWork()
	})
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
	t.Run("locked state check", checkUIExitLocked)
	t.Run("state check join", checkUIStateJoin)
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

func awaitUIShutdown[T any](t *testing.T, c *consoleControl, signal <-chan T) T {
	t.Helper()
	// Allow for scheduling and Shutdown's connection polling around the configured wait.
	timer := time.NewTimer(10 * c.shutdownWait)
	defer timer.Stop()
	select {
	case value := <-signal:
		return value
	case <-timer.C:
		t.Fatal("UI shutdown did not advance within the test budget")
		var zero T
		return zero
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
	awaitUIShutdown(t, f.c, done)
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

func checkUIExitLocked(t *testing.T) {
	testHome(t)
	clock := &uiTestClock{alarms: make(chan uiTestAlarm, 2)}
	locked, rescue := make(chan struct{}), make(chan struct{})
	type observation struct {
		at  time.Time
		err error
	}
	returned := make(chan observation, 1)
	checking, checked := make(chan struct{}), make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseCheck := func() { releaseOnce.Do(func() { close(release) }) }
	f := newUIShutdown(t, func(f *uiShutdownTest) {
		f.after = clock.after
		f.c.shutdownWait = 300 * time.Millisecond
		initialState := f.c.engineState
		f.c.engineState = func(ctx context.Context, project string) (consoleRow, error) {
			_, err := initialState(ctx, project)
			return consoleRow{"pid": 1, "next_ready": true}, err
		}
		nowCalls := 0
		f.c.now = func() time.Time {
			nowCalls++
			if nowCalls == 4 { // The notified check computes its deadline outside control.mu.
				close(checking)
				<-release
				close(checked)
			}
			return time.Unix(100, 0)
		}
		f.c.projectAdd = func(ctx context.Context, _ arguments, _ string, _ io.Writer) (int, error) {
			f.c.mu.Lock()
			defer f.c.mu.Unlock()
			close(locked)
			select {
			case <-ctx.Done():
				returned <- observation{time.Now(), ctx.Err()}
			case <-rescue:
			}
			return 1, ctx.Err()
		}
	})
	// Only a failing test releases the request without server cancellation.
	defer close(rescue)
	defer releaseCheck()
	alarm := nextUIAlarm(t, clock, 15*time.Second)
	client := make(chan observation, 1)
	body := fmt.Sprintf(`{"name":"new","path":%q}`, t.TempDir())
	go func() {
		resp, err := f.request(t, "POST", "/project/add", body)
		at := time.Now()
		if resp != nil {
			resp.Body.Close()
		}
		client <- observation{at, err}
	}()
	awaitUIShutdown(t, f.c, locked)
	f.c.signals.change(f.c.home, []string{"run.state"})
	awaitUIShutdown(t, f.c, alarm.stopped) // The notified check was dispatched while the request held control.mu.
	started := time.Now()
	f.stop()
	observe := func(event string, signal <-chan observation) error {
		t.Helper()
		result := awaitUIShutdown(t, f.c, signal)
		elapsed, wait := result.at.Sub(started), f.c.shutdownWait
		// Give the server, client, and timers scheduling slack, not another drain window.
		if latest := wait + 150*time.Millisecond; elapsed < wait || elapsed > latest {
			t.Errorf("%s %v after UI cancellation, want [%v, %v]", event, elapsed, wait, latest)
		}
		return result.err
	}
	if err := observe("request canceled", returned); !errors.Is(err, context.Canceled) {
		t.Fatal("forced shutdown did not cancel the locked request", err)
	}
	if err := observe("connection closed", client); err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("locked HTTP request was not disconnected by the server", err)
	}
	f.forceWarning(t)
	awaitUIShutdown(t, f.c, checking)
	releaseCheck()
	f.finish(t, nil, false)
	select {
	case <-checked:
	default:
		t.Error("UI exited before the pending state check finished")
	}
}

func checkUIStateJoin(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		c := newConsoleControl(ctx, t.TempDir(), "", newConsoleSignals(ctx))
		c.engineState = func(context.Context, string) (consoleRow, error) {
			return consoleRow{"pid": 1, "next_ready": true}, nil
		}
		entered, release := make(chan struct{}), make(chan struct{})
		nowCalls := 0
		c.now = func() time.Time {
			nowCalls++
			if nowCalls == 2 { // Hold deadline calculation after the check has released control.mu.
				close(entered)
				<-release
			}
			return time.Unix(100, 0)
		}
		exited := make(chan struct{})
		go func() { defer close(exited); _, _ = consoleUIExitWait(ctx, c, nil, uiUpdateAfter, nil) }()
		<-entered
		cancel()
		<-exited
		joined := make(chan struct{})
		go func() { c.joinWork(); close(joined) }()
		synctest.Wait()
		screenStillWaiting(t, joined)
		close(release)
		<-joined
	})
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
	awaitUIShutdown(t, f.c, canceled)
	// Check disconnect while the handler is still held, then let the join finish.
	awaitUIShutdown(t, f.c, requestDone)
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
	after      uiUpdateTimer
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
	f := &uiShutdownTest{c: c, store: s, stop: cancel, address: address, client: &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}, done: make(chan error, 1), logs: make(chan string, 4)}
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
	go func() {
		defer close(closed)
		if f.after == nil {
			f.done <- c.serveConsole(ctx, cancel, s, address, "")
			return
		}
		next, err := serveConsoleControl(ctx, cancel, s, project, address, "", c, f.after)
		if next != "" {
			t.Error("external cancellation selected a replacement", next)
		}
		f.done <- err
	}()
	t.Cleanup(func() {
		cancel()
		awaitSignal(t, closed)
		f.client.CloseIdleConnections()
	})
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
	line := awaitUIShutdown(t, f.c, f.logs)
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
