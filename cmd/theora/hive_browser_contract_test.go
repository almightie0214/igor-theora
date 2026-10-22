package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestHivePortalBrowser(t *testing.T) {
	t.Run("ChromeIsDefault", caseBrowserChrome)
	t.Run("EdgeOtherwise", caseBrowserEdge)
	t.Run("InstallNotice", caseBrowserMissing)
	t.Run("LoginWindowClosed", caseBrowserLoginWindow)
	t.Run("WindowDidNotStart", caseBrowserWindowMissing)
	t.Run("LoginTimeout", caseBrowserLoginTimeout)
	t.Run("LoginCancelled", caseBrowserLoginCancelled)
	t.Run("CookiesRead", caseBrowserCookies)
	t.Run("DebugUpgradeRefused", caseBrowserUpgradeRefused)
	t.Run("DebugFrameSplit", caseBrowserSplitFrame)
	t.Run("DebugFrameLarge", caseBrowserLargeFrame)
	t.Run("DebugFrameTooLarge", caseBrowserFrameTooLarge)
	t.Run("ErrorsHoldNoSecret", caseBrowserSecretFree)
	t.Run("DebugNoReply", caseBrowserNoReply)
}

// browserFixture replaces the registry reads, the process start, and the login
// clock, so every step after the choice runs without a real browser on any OS.
type browserFixture struct {
	t      *testing.T
	mu     sync.Mutex
	at     time.Time
	step   func(int)
	steps  int
	starts []browserRun
	stops  int
	start  func(context.Context, string, []string) (func() error, error)
	progID string
	paths  map[string]string
}

// browserRun is one recorded start: the executable and its arguments.
type browserRun struct {
	path string
	args []string
}

func newBrowserFixture(t *testing.T) *browserFixture {
	f := &browserFixture{t: t, at: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC), paths: map[string]string{}, progID: "ChromeHTML"}
	savedProgID, savedAppPath, savedStart, savedNow, savedSleep := browserProgID, browserAppPath, browserStart, browserNow, browserSleep
	browserProgID = func() (string, error) { return f.progID, nil }
	browserAppPath = func(name string) (string, error) {
		path, ok := f.paths[name]
		if !ok {
			return "", os.ErrNotExist
		}
		return path, nil
	}
	browserStart = func(ctx context.Context, path string, args []string) (func() error, error) {
		f.mu.Lock()
		f.starts = append(f.starts, browserRun{path: path, args: append([]string(nil), args...)})
		start := f.start
		f.mu.Unlock()
		if start != nil {
			return start(ctx, path, args)
		}
		return f.stop, nil
	}
	browserNow = f.now
	browserSleep = f.sleep
	t.Cleanup(func() {
		browserProgID, browserAppPath, browserStart, browserNow, browserSleep = savedProgID, savedAppPath, savedStart, savedNow, savedSleep
	})
	return f
}

func (f *browserFixture) now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.at
}

// sleep advances the fake clock one step and runs the step hook, which is how a
// test makes the profile lock appear or disappear between polls.
func (f *browserFixture) sleep(ctx context.Context, step time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f.mu.Lock()
	f.at = f.at.Add(step)
	f.steps++
	hook := f.step
	f.mu.Unlock()
	if hook != nil {
		hook(f.steps)
	}
	return nil
}

// stop is the fake launcher's own release: it counts the calls so a test can see
// the browser was not left behind.
func (f *browserFixture) stop() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stops++
	return nil
}

// clearStart forgets the recorded starts and the launcher hook, so a later path
// starts the plain fake browser.
func (f *browserFixture) clearStart() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.starts, f.start = nil, nil
}

func (f *browserFixture) runs() []browserRun {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]browserRun(nil), f.starts...)
}

// wantStop checks that the browser was released exactly once on this path.
func (f *browserFixture) wantStop() {
	f.mu.Lock()
	stops := f.stops
	f.mu.Unlock()
	if stops != 1 {
		f.t.Fatalf("stop called %d times; want once", stops)
	}
}

// wantRun returns the arguments of the recorded start at index joined by newline
// with a leading and trailing newline, so a flag check cannot match a prefix.
func (f *browserFixture) wantRun(index int) string {
	runs := f.runs()
	if len(runs) <= index {
		f.t.Fatalf("browser started %d times; want at least %d", len(runs), index+1)
	}
	return "\n" + strings.Join(runs[index].args, "\n") + "\n"
}

// wantFlags checks that args holds every wanted flag or argument as one whole
// entry and none of the forbidden ones anywhere.
func (f *browserFixture) wantFlags(args string, want, forbidden []string) {
	for _, flag := range forbidden {
		if strings.Contains(args, flag) {
			f.t.Fatalf("the browser was started with %s: %s", flag, args)
		}
	}
	for _, entry := range want {
		if !strings.Contains(args, entry+"\n") {
			f.t.Fatalf("browser arguments lack %q: %s", entry, args)
		}
	}
}

// installPath records an installed browser and returns its executable path.
func (f *browserFixture) installPath(name string) string {
	path := filepath.Join(f.t.TempDir(), name)
	writeTestFile(f.t, path, "binary")
	f.paths[name] = path
	return path
}

func caseBrowserChrome(t *testing.T) {
	f := newBrowserFixture(t)
	chrome := f.installPath("chrome.exe")
	edge := f.installPath("msedge.exe")
	f.progID = "ChromeHTML"
	if got, err := findBrowserExecutable(); err != nil || got != chrome {
		t.Fatalf("default Chrome was not chosen: %q %v", got, err)
	}
	// The default handler alone is not enough: without its executable the login
	// falls to Edge rather than opening nothing (§8.1).
	f.paths = map[string]string{"msedge.exe": edge}
	if got, err := findBrowserExecutable(); err != nil || got != edge {
		t.Fatalf("missing Chrome executable did not fall to Edge: %q %v", got, err)
	}
}

func caseBrowserEdge(t *testing.T) {
	f := newBrowserFixture(t)
	edge := f.installPath("msedge.exe")
	f.installPath("chrome.exe")
	f.progID = "BraveHTML"
	if got, err := findBrowserExecutable(); err != nil || got != edge {
		t.Fatalf("a non-Chrome default did not choose Edge: %q %v", got, err)
	}
}

func caseBrowserMissing(t *testing.T) {
	f := newBrowserFixture(t)
	f.progID = "BraveHTML"
	if _, err := findBrowserExecutable(); err != errBrowserMissing || err.Error() != "Chrome 또는 Edge를 설치하세요" {
		t.Fatalf("missing browsers did not explain the installation: %v", err)
	}
	if err := openLogin(contractContext(t), filepath.Join(t.TempDir(), "profile"), "https://portal.thehive.ai/"); err != errBrowserMissing {
		t.Fatalf("login without a browser: %v", err)
	}
	if len(f.runs()) != 0 {
		t.Fatal("a browser was started without an executable")
	}
}

// caseBrowserLoginWindow checks the window is opened with its own profile and no
// automation flag, and that the profile lock appearing and disappearing is what
// ends the wait.
func caseBrowserLoginWindow(t *testing.T) {
	f := newBrowserFixture(t)
	f.installPath("msedge.exe")
	profile := filepath.Join(t.TempDir(), "profile")
	// The window takes the profile after two polls and releases it two polls later.
	lock := filepath.Join(profile, profileLock)
	f.step = func(step int) {
		switch step {
		case 2:
			writeTestFile(t, lock, "")
		case 4:
			if err := os.Remove(lock); err != nil {
				t.Error(err)
			}
		}
	}
	if err := openLogin(contractContext(t), profile, "https://portal.thehive.ai/"); err != nil {
		t.Fatal(err)
	}
	f.wantStop()
	f.wantFlags(f.wantRun(0),
		[]string{"--user-data-dir=" + profile, "--no-first-run", "--no-default-browser-check", "--new-window", "https://portal.thehive.ai/"},
		[]string{"--remote-debugging-port", "--enable-automation"})
}

func caseBrowserWindowMissing(t *testing.T) {
	f := newBrowserFixture(t)
	f.installPath("msedge.exe")
	err := openLogin(contractContext(t), filepath.Join(t.TempDir(), "profile"), "https://portal.thehive.ai/")
	if err != errBrowserNotStarted || err.Error() != "브라우저를 띄우지 못함" {
		t.Fatalf("a window that never took the profile: %v", err)
	}
	if f.steps != 10 {
		t.Fatalf("gave up after %d polls; want the 10 second window", f.steps)
	}
	f.wantStop()
}

func caseBrowserLoginTimeout(t *testing.T) {
	f := newBrowserFixture(t)
	f.installPath("msedge.exe")
	profile := filepath.Join(t.TempDir(), "profile")
	// The lock stays: the operator never closed the window.
	writeTestFile(t, filepath.Join(profile, profileLock), "")
	err := openLogin(contractContext(t), profile, "https://portal.thehive.ai/")
	if err != errLoginTimeout || err.Error() != "로그인 시간 초과" {
		t.Fatalf("an unclosed window: %v", err)
	}
	if len(f.runs()) != 1 {
		t.Fatal("the timeout started another browser")
	}
	f.wantStop()
}

func caseBrowserLoginCancelled(t *testing.T) {
	f := newBrowserFixture(t)
	f.installPath("msedge.exe")
	ctx, cancel := context.WithCancel(contractContext(t))
	cancel()
	if err := openLogin(ctx, filepath.Join(t.TempDir(), "profile"), "https://portal.thehive.ai/"); err != context.Canceled {
		t.Fatalf("cancellation returned %v", err)
	}
	if f.steps != 0 {
		t.Fatalf("cancellation waited %d polls", f.steps)
	}
	f.wantStop()
}

// devToolsFake is one fake DevTools WebSocket: it records the request frame and
// hands the connection to reply, which answers or stays silent.
type devToolsFake struct {
	requests chan string
	reply    func(net.Conn)
}

// serve hijacks the connection, answers the upgrade, and reads one client frame.
func (d *devToolsFake) serve(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Upgrade") != "websocket" || r.URL.Path != "/devtools/browser/test" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	conn, buffered, err := w.(http.Hijacker).Hijack()
	if err != nil {
		return
	}
	defer conn.Close()
	fmt.Fprint(buffered, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: fake\r\n\r\n")
	if err := buffered.Flush(); err != nil {
		return
	}
	payload, err := readClientFrame(buffered)
	if err != nil {
		return
	}
	d.requests <- payload
	if d.reply != nil {
		d.reply(conn)
	}
	_, _ = io.Copy(io.Discard, buffered)
}

// readClientFrame reads one masked text frame and unmasks it.
func readClientFrame(reader io.Reader) (string, error) {
	head := make([]byte, 2)
	if _, err := io.ReadFull(reader, head); err != nil {
		return "", err
	}
	if head[0] != 0x81 || head[1]&0x80 == 0 {
		return "", fmt.Errorf("a client frame must be one masked text frame")
	}
	mask := make([]byte, 4)
	if _, err := io.ReadFull(reader, mask); err != nil {
		return "", err
	}
	payload := make([]byte, int(head[1]&0x7f))
	if _, err := io.ReadFull(reader, payload); err != nil {
		return "", err
	}
	for index := range payload {
		payload[index] ^= mask[index%4]
	}
	return string(payload), nil
}

// writeTextFrame sends one unmasked text frame with its length in the short, the
// 16-bit, or the 64-bit form, so a test can reach every length bound.
func writeTextFrame(conn net.Conn, text string) {
	payload := []byte(text)
	frame := []byte{0x81}
	switch {
	case len(payload) < 126:
		frame = append(frame, byte(len(payload)))
	case len(payload) < 65536:
		length := make([]byte, 2)
		binary.BigEndian.PutUint16(length, uint16(len(payload)))
		frame = append(append(frame, 126), length...)
	default:
		length := make([]byte, 8)
		binary.BigEndian.PutUint64(length, uint64(len(payload)))
		frame = append(append(frame, 127), length...)
	}
	_, _ = conn.Write(append(frame, payload...))
}

// startHeadless installs the launcher's behaviour for the cookie read: the stale
// port file must be gone and the browser writes its own in its place.
func startHeadless(t *testing.T, f *browserFixture, profile, server string) {
	active := filepath.Join(profile, devToolsPort)
	f.start = func(context.Context, string, []string) (func() error, error) {
		if _, err := os.Stat(active); !os.IsNotExist(err) {
			t.Errorf("the stale port file was still there when the browser started: %v", err)
		}
		_, port, err := net.SplitHostPort(server)
		if err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, active, port+"\n/devtools/browser/test\n")
		return f.stop, nil
	}
}

func caseBrowserCookies(t *testing.T) {
	f := newBrowserFixture(t)
	f.installPath("msedge.exe")
	server := &devToolsFake{requests: make(chan string, 4), reply: func(conn net.Conn) {
		writeTextFrame(conn, `{"id":1,"result":{"cookies":[{"name":"hive-portal-production","value":"secret","domain":".thehive.ai","path":"/","expires":-1}]}}`)
	}}
	srv := httptest.NewServer(http.HandlerFunc(server.serve))
	defer srv.Close()
	profile := filepath.Join(t.TempDir(), "profile")
	writeTestFile(t, filepath.Join(profile, devToolsPort), "1\n/devtools/browser/stale\n")
	startHeadless(t, f, profile, srv.Listener.Addr().String())
	cookies, err := readCookies(contractContext(t), profile)
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(cookies)
	want, marshalErr := json.Marshal([]cdpCookie{{Name: "hive-portal-production", Value: "secret", Domain: ".thehive.ai", Path: "/", Expires: -1}})
	if err != nil || marshalErr != nil || string(got) != string(want) {
		t.Fatalf("cookies = %s; want %s", got, want)
	}
	select {
	case request := <-server.requests:
		if request != `{"id":1,"method":"Storage.getCookies"}` {
			t.Fatalf("debug request = %s", request)
		}
	case <-contractContext(t).Done():
		t.Fatal("the fake DevTools server received no request")
	}
	f.wantFlags(f.wantRun(0),
		[]string{"--headless=new", "--user-data-dir=" + profile, "--remote-debugging-port=0", "about:blank"}, nil)
	f.wantStop()
}

func caseBrowserUpgradeRefused(t *testing.T) {
	f := newBrowserFixture(t)
	f.installPath("msedge.exe")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusBadRequest) }))
	defer srv.Close()
	profile := filepath.Join(t.TempDir(), "profile")
	startHeadless(t, f, profile, srv.Listener.Addr().String())
	if _, err := readCookies(contractContext(t), profile); err == nil {
		t.Fatal("a refused upgrade returned cookies")
	}
	f.wantStop()
}

func caseBrowserSplitFrame(t *testing.T) {
	f := newBrowserFixture(t)
	f.installPath("msedge.exe")
	server := &devToolsFake{requests: make(chan string, 4), reply: func(conn net.Conn) {
		// A continuation frame is not one complete answer.
		if _, err := conn.Write([]byte{0x01, 2, 'h', 'i'}); err != nil {
			return
		}
		writeTextFrame(conn, `{"id":1,"result":{"cookies":[]}}`)
	}}
	srv := httptest.NewServer(http.HandlerFunc(server.serve))
	defer srv.Close()
	profile := filepath.Join(t.TempDir(), "profile")
	startHeadless(t, f, profile, srv.Listener.Addr().String())
	if _, err := readCookies(contractContext(t), profile); err == nil {
		t.Fatal("a fragmented answer was accepted")
	}
	f.wantStop()
}

// caseBrowserLargeFrame checks an answer between 64KiB and the 1MiB bound. Such a
// frame uses the 64-bit WebSocket length form, which a single-short-frame reader
// would reject; a cookie answer reaches that size once the profile has cookies of
// several sites.
func caseBrowserLargeFrame(t *testing.T) {
	f := newBrowserFixture(t)
	f.installPath("msedge.exe")
	padding := strings.Repeat("p", 200*1024)
	reply := fmt.Sprintf(`{"id":1,"result":{"cookies":[{"name":"hive-portal-production","value":%q,"domain":".thehive.ai","path":"/","expires":-1}]}}`, padding)
	server := &devToolsFake{requests: make(chan string, 4), reply: func(conn net.Conn) { writeTextFrame(conn, reply) }}
	srv := httptest.NewServer(http.HandlerFunc(server.serve))
	defer srv.Close()
	profile := filepath.Join(t.TempDir(), "profile")
	startHeadless(t, f, profile, srv.Listener.Addr().String())
	cookies, err := readCookies(contractContext(t), profile)
	if err != nil || len(cookies) != 1 || cookies[0].Value != padding {
		t.Fatalf("a %d byte answer was not read: %v", len(reply), err)
	}
	f.wantStop()
}

// caseBrowserFrameTooLarge checks that an answer above the 1MiB bound is refused
// rather than allocated.
func caseBrowserFrameTooLarge(t *testing.T) {
	f := newBrowserFixture(t)
	f.installPath("msedge.exe")
	oversize := strings.Repeat("x", devToolsFrameLimit+1)
	server := &devToolsFake{requests: make(chan string, 4), reply: func(conn net.Conn) { writeTextFrame(conn, oversize) }}
	srv := httptest.NewServer(http.HandlerFunc(server.serve))
	defer srv.Close()
	profile := filepath.Join(t.TempDir(), "profile")
	startHeadless(t, f, profile, srv.Listener.Addr().String())
	if _, err := readCookies(contractContext(t), profile); err != errBrowserDebug {
		t.Fatalf("an over-limit answer returned %v", err)
	}
	f.wantStop()
}

// secretPath is a profile folder whose name stands in for the secret inside it.
const secretPath = "session-cookie-of-the-operator"

// caseBrowserSecretFree checks that no browser error carries a profile path or a
// DevTools answer. A profile folder holds the cookies of every site the operator
// signed in to, so both are secrets (§13).
func caseBrowserSecretFree(t *testing.T) {
	f := newBrowserFixture(t)
	f.installPath("msedge.exe")
	profile := filepath.Join(t.TempDir(), secretPath)
	// A non-empty folder where the port file should be: it cannot be removed, so
	// the failure carries a path.
	writeTestFile(t, filepath.Join(profile, devToolsPort, "child"), "")
	if _, err := readCookies(contractContext(t), profile); err != errBrowserProfile {
		t.Fatalf("an unreadable profile returned %v", err)
	}
	if strings.Contains(errBrowserProfile.Error(), secretPath) || !strings.Contains(errBrowserProfile.Error(), "프로필") {
		t.Fatalf("the profile error is not fixed text: %q", errBrowserProfile)
	}

	// A DevTools error carries a cookie value in its text.
	server := &devToolsFake{requests: make(chan string, 4), reply: func(conn net.Conn) {
		writeTextFrame(conn, `{"id":1,"error":{"message":"cannot read cookie `+secretPath+`"}}`)
	}}
	srv := httptest.NewServer(http.HandlerFunc(server.serve))
	defer srv.Close()
	second := filepath.Join(t.TempDir(), "profile")
	startHeadless(t, f, second, srv.Listener.Addr().String())
	_, err := readCookies(contractContext(t), second)
	if err != errBrowserDebug || strings.Contains(err.Error(), secretPath) {
		t.Fatalf("a DevTools answer reached the error: %v", err)
	}
	// A malformed answer is quoted by its decoder, so that text is handled too.
	server.reply = func(conn net.Conn) {
		writeTextFrame(conn, `{"id":1,"result":`+secretPath)
	}
	third := filepath.Join(t.TempDir(), "profile")
	startHeadless(t, f, third, srv.Listener.Addr().String())
	_, err = readCookies(contractContext(t), third)
	if err != errBrowserDebug || strings.Contains(err.Error(), secretPath) {
		t.Fatalf("a malformed answer reached the error: %v", err)
	}
	// The same bounds hold for a login window that never takes its profile.
	f.clearStart()
	if err := openLogin(contractContext(t), filepath.Join(t.TempDir(), secretPath), "https://portal.thehive.ai/"); err != errBrowserNotStarted || strings.Contains(err.Error(), secretPath) {
		t.Fatalf("the window error carries the profile: %v", err)
	}
}

func caseBrowserNoReply(t *testing.T) {
	f := newBrowserFixture(t)
	f.installPath("msedge.exe")
	server := &devToolsFake{requests: make(chan string, 4)}
	srv := httptest.NewServer(http.HandlerFunc(server.serve))
	defer srv.Close()
	profile := filepath.Join(t.TempDir(), "profile")
	startHeadless(t, f, profile, srv.Listener.Addr().String())
	if _, err := readCookies(contractContext(t), profile); err == nil {
		t.Fatal("an unresponsive debug connection returned cookies")
	}
	select {
	case <-server.requests:
	case <-contractContext(t).Done():
		t.Fatal("the fake DevTools server received no request")
	}
	f.wantStop()
}
